# Odysseus

見積・予定の工数と実績の工数を突き合わせ、次の見積もりに生かす。金額は工数を補う目安で、予定原価は扱わない（`docs/再設計.md` の第5節）。利用者は README を読まずに使う。画面だけで分かるようにし、注記を増やさずラベルと数字の内訳で伝える。ブランチ名は作業内容に応じて決める（厳密な命名ルールはない）。コミットする前に現在のブランチ名を確認し、必要なら作業用ブランチへ移ってからコミットする。push は頼まれたときだけ。

## シェルコマンドの実行ルール

この環境は Windows の PowerShell です。コマンドを実行するときは次を守る。

- コマンドは1回に1つずつ実行する。`;`、`&&`、`|` でつながない。
- `$env:` などで環境変数を設定してからコマンドを実行しない。
- `Write-Host` で終了コードを表示するなど、確認のためのコマンドを後ろに付けない。
- bash の書き方（ヒアドキュメント `<<'EOF'`、`$(cat ...)` など）は使わない。

### Go

- ビルドは次を単体で実行する。

  ```powershell
  go build -trimpath -ldflags "-s -w" -o odysseus.exe ./cmd/odysseus
  ```

- Windows の exe アイコンは `cmd/odysseus/winres/icon.png`。埋め込み用の `*.syso` は `cmd/odysseus` で次を実行して作る（リリース CI でも同じ）。

  ```powershell
  go-winres make --in winres/winres.json --arch amd64,arm64
  ```

- ブラウザの favicon は同じ PNG から作る。リポジトリの根で `go run ./tools/genicon`。出力は `internal/web/static/favicon.ico`。

- テストは `go test ./...` を単体で実行する。
- `CGO_ENABLED` は付けない。`go env` で設定済みで、ここでは `modernc.org/sqlite` と `pgx` の純 Go 実装だけを使う。昔の SQLite ドライバ（`mattn/go-sqlite3`）向けに付けていた指定は不要。
- CSS と HTML は実行ファイルに埋め込まれる。画面を変えたらビルドし直す。
- 開発中の素早い確認はリポジトリ根で `air`（`.air.toml` + `.env.air`）。`ODYSSEUS_DEV=1` で HTML/CSS はディスクから都度読む。再ビルド対象は Go と JSON の変更。翻訳（`locales/*.json`）は埋め込みなので、変えたら再ビルドが要る。待受は `127.0.0.1:8080`。

### Git

- `git add`、`git commit`、`git status` などは1つずつ別々に実行する。
- コミットメッセージは `-m` で直接渡す。複数行にするときは `-m` を複数回付ける。

  ```powershell
  git commit -m "1行目の要約" -m "本文"
  ```

## 構成

Go の単一実行ファイル。画面はサーバが返す HTML。PHP と Chef は捨て済み。詳細な合意は `docs/再設計.md`。利用者向けの起動手順は `README.md`。

- `cmd/odysseus` … 起動。待受の既定は `127.0.0.1:0`（空いているポート）。URL は起動ログに出す。
- `Dockerfile` … リリースのタグで `ghcr.io/landwarrior/odysseus` に公開するイメージ。`compose.yaml` は開発者がソースから作って SQLite で動かす用、`compose.postgres.yaml` は利用者が単体でダウンロードして公開イメージと PostgreSQL で動かす用。`go.mod` の Go の版を変えたら `Dockerfile` の `golang` のタグも合わせる。
- `internal/db` … 接続、`?` を PostgreSQL の `$1` に直す処理、マイグレーション、SQLite から PostgreSQL への移行（`odysseus migrate-data`、`copy.go`）。業務 SQL は書かない。テーブルを足したら `copyTables` にも足す。
- `internal/store` … テーブルの読み書き。`ctx` は中断用で、各関数では繰り返さない。
- `internal/calc` と `internal/report` … 金額と工数。分と円。データベースを知らない。
- `internal/web` … 画面。ハンドラの `w` は応答、`r` はリクエスト。

DB は `ODYSSEUS_DB_DRIVER=sqlite|postgres`。SQLite が既定。MySQL は未対応。主キーが `TEXT` なので、入れるなら `VARCHAR` に替える必要がある。

Go のドキュメントは `//` を宣言の直前に置く。仮引数は本文で名前を出して書く。`@param` はない。

初期管理者は `admin`。パスワードは起動ログと `data/initial-admin.txt`。本人がパスワードを変更するとそのファイルは消える。人材に設定するパスワードは仮パスワード（8 文字以上）で、ログイン後に変更必須になる。

## 多言語対応

取り決めは `docs/再設計.md` の第 13 節。画面の文字を足したり変えたりするときは次を守る。

- 画面に出す文字はテンプレートや Go に直接書かず、`internal/i18n/locales/ja.json` と `en.json` の両方にキーを足して引く。テンプレートは `{{t "key"}}`（リンクを含む文は `{{th "key"}}`）、Go は `s.T(r, "key")`。
- 差し込みは `{name}` の名前付き。`{{t "key" "name" .Value}}`、`s.T(r, "key", "name", value)`。
- JS が出す文は、テンプレートで `data-*` 属性に入れて渡す。JS に日本語を書かない。
- 日付・年月の入力欄に `type="date"` / `type="month"` を使わない（表示がブラウザの言語に固定される）。`type="text" data-picker="date"`（年月は `"month"`）にすると、`datepicker.js` のカレンダーが付く。
- 登録データ（案件名、人材名など）と起動ログは訳さない。
- `go test ./...` が、使っているキーが ja と en にあること、英語の画面にひらがなが残らないことを確かめる。

## 幅を抑える画面

`main.process-page`、`main.role-page`、`main.person-page`（人材の追加・編集）は次を守る。一覧など表が主役の画面は、ウィンドウ幅いっぱいでよい。

- 幅は `min(100%, 1100px)`。1100px に達したあとは、ブラウザを広げても幅も中身も変えない。
- 左右余白は `24px` 固定。`vw` や `rem` にしない。根の文字サイズは `clamp(16px, 0.35vw + 14px, 20px)` なので、`rem` はウィンドウが広いほど大きくなり、1100px の内側を削る。
- これらの画面の文字とラベルは `16px` 固定。説明文（`.note`）だけ `0.92rem` のままなので、ウィンドウが広いと大きくなる。

## 工程画面と役割画面の行

ここは崩れやすい。行の中身は同じクラス（`process-add`、`process-list` など）を使う。入力はフローティングラベル（`.field`）。

- 登録済みの1行は、次の塊で折り返す。塊の中では折り返さない。
  1. 番号と上下移動（矢印アイコンボタン）
  2. 名前の入力。幅は空いている分を使う。下限 225px。
  3. 工程は背景色と「有効」を1塊。役割は「有効」だけ。
  4. 「保存」と「削除」。幅 126px、間隔 10px。削除は赤。
- 追加欄にもフローティングラベルの「名前」を付ける。新しい工程や役割は一覧の一番下に入る。
- 登録済み行の `.process-edit` は `display: contents` にし、子を行の flex に直接参加させる。

## 表と金額

- セルは縦方向の中央揃え。見出しは左寄せ。金額・工数のセルは `td.num` で右寄せ。
- 金額の入力は `yen-input`。表示時は3桁カンマ、フォーカス中は外す。受け取りは `calc.ParseYen`。
- 人材編集の単価（`.rate-row`）は表にせず、工程行と同様に背景付きの1行にする。円 / 時（請負）と円 / 月（準委任）を分けて持つ。登録済みと追加欄で同じ並びにし、広い画面では役割・適用開始日・円 / 時・円 / 月・操作の5列を等幅、狭い画面では2列にする。

## カード

ホームの進行中案件は、1件1枚のカードにする。予実画面の工程・タスクはグラフだけで示し、カードにしない（同じ数字の繰り返しになるため）。人材ごとの予実は出さない。

- ホームの案件は `ul.project-cards`、`li.project-card`、`dl.project-card-figures` を使う。ホームのカードは赤くせず、超過は横棒（`.meters`）だけで示す。操作ボタン（`.actions`）はカードの下端にそろえる。

## グラフ

グラフの値と座標は `internal/web/charts.go`、SVG は `internal/web/templates/charts.html`（`bar_chart`、`line_chart`）、ツールチップは `internal/web/static/charts.js` に置く。

- ホームの横棒（`.meters`）は例外で、SVG は `basic.html` に置く。値を文字で添えるので、ツールチップと `charts.js` は使わない。色も例外で、上限までは実績でも青にし、超過の赤と見分けやすくする（オレンジは赤と並ぶと紛らわしい）。
- CSP で `style` 属性が使えないので、幅と位置は SVG の属性で渡す。% は `{{pct .Pct}}`、px は `{{num .Y}}` のように書く。
- 系列色は `--series-1`（青）と `--series-2`（オレンジ）を使い、クラス `series-1` と `series-2` で付ける。予定・予算・受注金額など、これからのことや見込みは青（「青写真」の青）、実績は反対の色のオレンジにする。推移のグラフも、受注金額の横線は青、実績原価の累計はオレンジにする。色はライトとダークそれぞれの背景 `--paper` で色覚の差を検証してある。変えるときは両方で確かめ直す。
- 系列色を付けるのは棒・線・点と、凡例やツールチップの印だけにし、文字は文字の色のままにする。超過は `--danger`。
- 単位の違う原価と工数は別のグラフに分け、`.chart-pair` に並べる。
- 色だけに頼らず、凡例（`.chart-legend`）と、カード・表・ツールチップの数字で値を読めるようにする。推移のグラフは `.chart-table` に月ごとの値を持つ。
- 実績原価の比較相手は受注金額にする。ホームの原価の横棒は `実績原価 ÷ 受注金額`、推移の横線は受注金額。受注金額が未設定なら、どちらも出さない（`docs/再設計.md` の第5節）。
- ツールチップは SVG の `title` を使わず、`charts.js` で出す。対象の要素に `tabindex="0"`、`data-tip-value`、`data-tip-label`、`data-tip-series`、`aria-label` を付ける。横棒は `data-tip-note` に差分も入れる。JS は `textContent` で入れる。
- タスクのグラフは工程ごとに1つ（`groupTasks`）。目盛りは全工程でそろえる。
- 横棒の行の名前は `foreignObject` の中の `.row-name` に置く。長い名前は「…」で省略し、超過の印（`.flag`）は必ず残す。
- 横棒は `.bar` に横幅いっぱいの `.hit` を置き、短い棒や 0 の棒でも反応させる。
- 折れ線は `.line-chart .plot` の中に `.point` を置く。`data-x` は 0〜1000 の viewBox 上の横位置で、`.crosshair` の縦線をその位置に引く。`.point` の中には必ず `.dot` を置く（`charts.js` が位置の計算に使う）。
- `bar_chart` か `line_chart` を置く画面では `/static/charts.js` を読み込む。
