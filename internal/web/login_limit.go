package web

import (
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// loginWindow は失敗を数える期間です。最初の失敗からこの時間が過ぎると数え直します。
	loginWindow = 15 * time.Minute
	// loginMaxPerCode は、同じ接続元から同じユーザーコードへ許す失敗回数です。
	loginMaxPerCode = 5
	// loginMaxPerAddr は、同じ接続元から（ユーザーコードを問わず）許す失敗回数です。
	loginMaxPerAddr = 20
	// loginMaxKeys は覚えておく鍵の上限です。超えたら期限切れのものを捨てます。
	loginMaxKeys = 10000
)

// loginAttempt は1つの鍵について、期間内の失敗回数と最初の失敗時刻です。
type loginAttempt struct {
	count int
	first time.Time
}

// loginLimiter はログインの失敗回数を、接続元ごと・接続元とユーザーコードの組ごとに数えます。
// プロセスのメモリだけに持つので、再起動すると数え直しになります。
// 接続元だけでなくユーザーコードとの組でも数えるのは、他人の接続元から特定の利用者を締め出せないようにするためです。
type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
	now      func() time.Time
}

// newLoginLimiter は空の loginLimiter を返します。
func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: map[string]*loginAttempt{}, now: time.Now}
}

// begin は addr（接続元）から code へのログインを照合してよければ真を返し、失敗として先に1回数えます。
// 上限に達していれば数えずに偽を返します。
// 照合のあとで数えると、照合を待つ間に届いた同時のリクエストがすべて上限をすり抜けるため、確認と加算を一度に行います。
// 照合に成功したら succeed で取り消します。
func (l *loginLimiter) begin(addr, code string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.over(addrKey(addr), loginMaxPerAddr, now) || l.over(codeKey(addr, code), loginMaxPerCode, now) {
		return false
	}
	if len(l.attempts) >= loginMaxKeys {
		l.prune(now)
	}
	l.add(addrKey(addr), now)
	l.add(codeKey(addr, code), now)
	return true
}

// succeed は addr から code へのログイン成功で、その組の失敗回数を消します。
// 接続元全体の回数は、begin で先に数えた1回だけを戻し、それまでの失敗は残します。
func (l *loginLimiter) succeed(addr, code string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, codeKey(addr, code))
	if a, ok := l.attempts[addrKey(addr)]; ok {
		a.count--
		if a.count <= 0 {
			delete(l.attempts, addrKey(addr))
		}
	}
}

// over は key の期間内の失敗が max 回以上なら真です。期限切れなら消して偽です。
func (l *loginLimiter) over(key string, max int, now time.Time) bool {
	a, ok := l.attempts[key]
	if !ok {
		return false
	}
	if now.Sub(a.first) >= loginWindow {
		delete(l.attempts, key)
		return false
	}
	return a.count >= max
}

// add は key の失敗を1回足します。期限切れなら数え直します。
func (l *loginLimiter) add(key string, now time.Time) {
	a, ok := l.attempts[key]
	if !ok || now.Sub(a.first) >= loginWindow {
		l.attempts[key] = &loginAttempt{count: 1, first: now}
		return
	}
	a.count++
}

// prune は期限切れの鍵を捨てます。
func (l *loginLimiter) prune(now time.Time) {
	for key, a := range l.attempts {
		if now.Sub(a.first) >= loginWindow {
			delete(l.attempts, key)
		}
	}
}

func addrKey(addr string) string       { return "a\x00" + addr }
func codeKey(addr, code string) string { return "c\x00" + addr + "\x00" + code }

// remoteAddr は r の接続元 IP です。ポートは除きます。
// 前段のプロキシが付ける X-Forwarded-For は偽装できるので使いません。
func remoteAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
