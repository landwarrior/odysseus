package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoginLimiterCountsPerCodeAndAddr(t *testing.T) {
	clock := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	l := newLoginLimiter()
	l.now = func() time.Time { return clock }

	for i := 0; i < loginMaxPerCode; i++ {
		if !l.begin("10.0.0.1", "admin") {
			t.Fatalf("blocked too early at %d", i)
		}
	}
	if l.begin("10.0.0.1", "admin") {
		t.Fatal("should block after max failures")
	}
	// 他の接続元からは、同じ利用者でも締め出されない。
	if !l.begin("10.0.0.2", "admin") {
		t.Fatal("other address should not be blocked")
	}
	// 同じ接続元でも、別のユーザーコードは接続元の上限までは通す。
	for i := loginMaxPerCode; i < loginMaxPerAddr; i++ {
		if !l.begin("10.0.0.1", "code"+string(rune('a'+i))) {
			t.Fatalf("other code blocked too early at %d", i)
		}
	}
	if l.begin("10.0.0.1", "m01") {
		t.Fatal("address should be blocked after addr max")
	}
	// 期間が過ぎれば数え直す。
	clock = clock.Add(loginWindow)
	if !l.begin("10.0.0.1", "admin") || !l.begin("10.0.0.1", "m01") {
		t.Fatal("should unblock after window")
	}
}

func TestLoginLimiterSuccessClearsCode(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < loginMaxPerCode; i++ {
		l.begin("10.0.0.1", "admin")
	}
	l.succeed("10.0.0.1", "admin")
	if !l.begin("10.0.0.1", "admin") {
		t.Fatal("success should reset the code counter")
	}
}

// 成功したログインは接続元の失敗に数えず、それまでの失敗は残す。
func TestLoginLimiterSuccessKeepsAddrFailures(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < loginMaxPerAddr*2; i++ {
		if !l.begin("10.0.0.1", "admin") {
			t.Fatalf("successful login %d was counted as a failure", i)
		}
		l.succeed("10.0.0.1", "admin")
	}
	for i := 0; i < loginMaxPerAddr-1; i++ {
		l.begin("10.0.0.1", "code"+string(rune('a'+i)))
	}
	if !l.begin("10.0.0.1", "admin") {
		t.Fatal("blocked before addr max")
	}
	l.succeed("10.0.0.1", "admin")
	l.begin("10.0.0.1", "m01")
	if l.begin("10.0.0.1", "m02") {
		t.Fatal("success must not clear earlier address failures")
	}
}

// 同時に送っても、照合されるのは上限の回数まで。
func TestLoginLimitHoldsForConcurrentRequests(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	const n = 40
	codes := make([]int, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			res, err := http.PostForm(ts.URL+"/login", url.Values{"code": {"admin"}, "password": {"wrongpass"}})
			if err != nil {
				errs[i] = err
				return
			}
			res.Body.Close()
			codes[i] = res.StatusCode
		})
	}
	close(start)
	wg.Wait()
	count := map[int]int{}
	for i := range n {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		count[codes[i]]++
	}
	if count[http.StatusBadRequest] != loginMaxPerCode || count[http.StatusTooManyRequests] != n-loginMaxPerCode {
		t.Fatalf("status counts = %v, want %d checked", count, loginMaxPerCode)
	}
}

func TestLoginIsBlockedAfterRepeatedFailures(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	for i := 0; i < loginMaxPerCode; i++ {
		res, err := http.PostForm(ts.URL+"/login", url.Values{"code": {"admin"}, "password": {"wrongpass"}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("failure %d: status %d", i, res.StatusCode)
		}
	}
	// 正しいパスワードでも、期間内は照合せずに断る。
	c := newClient(t, ts.URL)
	res, err := c.http.PostForm(ts.URL+"/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("blocked login: status %d", res.StatusCode)
	}
	if _, ok := c.http.Jar.(*memJar).cookies["odysseus_session"]; ok {
		t.Fatal("blocked login must not issue a session")
	}
}

func TestLoginUnknownCodeShowsSameMessage(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	c := newClient(t, ts.URL)
	res, err := c.http.PostForm(ts.URL+"/login", url.Values{"code": {"nobody"}, "password": {"whatever1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "ユーザーコードまたはパスワードが違います。") {
		t.Fatalf("unknown code: %d\n%s", res.StatusCode, body)
	}
}
