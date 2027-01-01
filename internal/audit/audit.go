// Package audit は、認証とデータ変更の監査ログを1行1件の JSON で書きます。
//
// 出力先が空のときは何も書きません。個人の PC で試すときに、ログファイルを作らないためです。
package audit

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// maxBytes は1ファイルの上限です。超えたら世代をずらします。
	maxBytes = 10 << 20
	// keepFiles は残す古い世代の数です。audit.log.1 から audit.log.5 までです。
	keepFiles = 5
	rotateExt = ".rotating"
)

// Event は監査ログの1件です。パスワード、クッキー、CSRF トークンは入れません。
// TargetID は対象の ID、Target はコードや名前です。片方しか無い操作でも、分かる方を残します。
type Event struct {
	Time     string `json:"ts"`
	Result   string `json:"result"`
	Action   string `json:"action"`
	ActorID  string `json:"actor_id,omitempty"`
	Actor    string `json:"actor,omitempty"`
	TargetID string `json:"target_id,omitempty"`
	Target   string `json:"target,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Addr     string `json:"addr,omitempty"`
}

// Logger は監査ログの書き込み先です。nil のときは何もしません。
type Logger struct {
	mu       sync.Mutex
	dest     string
	file     *os.File
	toStderr bool
	now      func() time.Time
	limit    int64
	keep     int
	rename   func(oldpath, newpath string) error
}

// Open は dest（出力先）を開きます。dest が空なら nil を返します。
// dest が stderr なら標準エラー、それ以外は baseDir からの相対パスか絶対パスのファイルです。
// ファイルは無ければ作り、あれば追記します。開けないときは error です。
func Open(baseDir, dest string) (*Logger, error) {
	if dest == "" {
		return nil, nil
	}
	l := &Logger{dest: dest, now: time.Now, limit: maxBytes, keep: keepFiles, rename: os.Rename}
	if dest == "stderr" {
		l.toStderr = true
		return l, nil
	}
	path := dest
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, path)
	}
	l.dest = path
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("監査ログの置き場を作れません (%s): %w", path, err)
	}
	recoverRotating(path)
	if err := l.openFile(); err != nil {
		return nil, err
	}
	return l, nil
}

// Dest は l の出力先です。ファイルなら解決後のパス、stderr なら stderr です。
func (l *Logger) Dest() string {
	if l == nil {
		return ""
	}
	return l.dest
}

// Write は e を1行の JSON で書きます。l が nil なら何もしません。
// 書き込みや世代の入れ替えに失敗したときは、通常のログへ出します。ファイルが閉じていれば開き直します。
func (l *Logger) Write(e Event) {
	if l == nil {
		return
	}
	if e.Time == "" {
		e.Time = l.now().Format(time.RFC3339)
	}
	line, err := json.Marshal(e)
	if err != nil {
		log.Printf("監査ログを JSON にできません: %v", err)
		return
	}
	line = append(line, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.toStderr {
		if _, err := os.Stderr.Write(line); err != nil {
			log.Printf("監査ログを標準エラーへ書けません: %v", err)
		}
		return
	}
	if err := l.ensureFile(); err != nil {
		log.Printf("監査ログを開けません (%s): %v", l.dest, err)
		return
	}
	if err := l.rotateIfNeeded(int64(len(line))); err != nil {
		log.Printf("監査ログの世代をずらせません (%s): %v", l.dest, err)
		if err := l.ensureFile(); err != nil {
			log.Printf("監査ログを開けません (%s): %v", l.dest, err)
			return
		}
	}
	if l.file == nil {
		log.Printf("監査ログのファイルが開いていません (%s)", l.dest)
		return
	}
	if _, err := l.file.Write(line); err != nil {
		log.Printf("監査ログを書けません (%s): %v", l.dest, err)
	}
}

// Close はファイルを閉じます。stderr と nil では何もしません。
func (l *Logger) Close() error {
	if l == nil || l.toStderr {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

func (l *Logger) ensureFile() error {
	if l.file != nil {
		return nil
	}
	return l.openFile()
}

func (l *Logger) openFile() error {
	f, err := os.OpenFile(l.dest, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("監査ログを開けません (%s): %w", l.dest, err)
	}
	l.file = f
	return nil
}

func (l *Logger) rotateIfNeeded(next int64) error {
	info, err := l.file.Stat()
	if err != nil {
		return err
	}
	if info.Size()+next <= l.limit {
		return nil
	}
	if err := l.file.Close(); err != nil {
		l.file = nil
		return err
	}
	l.file = nil
	if err := rotateFiles(l.dest, l.keep, l.rename); err != nil {
		_ = l.openFile()
		return err
	}
	return l.openFile()
}

// rotateFiles は path を1世代ずらします。先に現行ファイルを一時名へ動かし、成功したときだけ古い世代をずらします。
// 現行ファイルを動かせないときは、何も消さずに error を返します。
// 空き番号があるときはそこまでだけずらし、いちばん古い世代を消すのは空きが無いときだけです。
// 途中で改名に失敗したら、ずらした世代を戻します。
func rotateFiles(path string, keep int, rename func(string, string) error) error {
	tmp := path + rotateExt
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := rename(path, tmp); err != nil {
		return err
	}
	slot := firstEmptyGeneration(path, keep)
	if slot == 0 {
		_ = os.Remove(fmt.Sprintf("%s.%d", path, keep))
		slot = keep
	}
	moved, err := shiftGenerations(path, slot, rename)
	if err != nil {
		undoShift(path, moved, rename)
		_ = rename(tmp, path)
		return err
	}
	if err := rename(tmp, path+".1"); err != nil {
		undoShift(path, moved, rename)
		_ = rename(tmp, path)
		return err
	}
	return nil
}

// firstEmptyGeneration は path.1 から順に見て、最初に無い番号を返します。全部あれば 0 です。
func firstEmptyGeneration(path string, keep int) int {
	for i := 1; i <= keep; i++ {
		if _, err := os.Stat(fmt.Sprintf("%s.%d", path, i)); os.IsNotExist(err) {
			return i
		}
	}
	return 0
}

// recoverRotating は、前回の世代入れ替えが途中で止まり現行ファイルが無いとき、一時名を戻します。
func recoverRotating(path string) {
	if _, err := os.Stat(path); err == nil {
		return
	}
	tmp := path + rotateExt
	if _, err := os.Stat(tmp); err == nil {
		_ = os.Rename(tmp, path)
	}
}

// shiftGenerations は slot が空いている前提で、slot-1 から 1 までを1つずつ上へずらします。
// 動かした番号（移動前）を返します。
func shiftGenerations(path string, slot int, rename func(string, string) error) ([]int, error) {
	var moved []int
	for i := slot - 1; i >= 1; i-- {
		from := fmt.Sprintf("%s.%d", path, i)
		to := fmt.Sprintf("%s.%d", path, i+1)
		if _, err := os.Stat(from); err == nil {
			if err := rename(from, to); err != nil {
				return moved, err
			}
			moved = append(moved, i)
		}
	}
	return moved, nil
}

// undoShift は shiftGenerations で動かした世代を元の番号へ戻します。
func undoShift(path string, moved []int, rename func(string, string) error) {
	for i := len(moved) - 1; i >= 0; i-- {
		from := fmt.Sprintf("%s.%d", path, moved[i]+1)
		to := fmt.Sprintf("%s.%d", path, moved[i])
		_ = rename(from, to)
	}
}
