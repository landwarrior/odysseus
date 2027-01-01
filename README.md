<p align="center">
  <picture>
    <img src="cmd/odysseus/winres/icon.png" alt="Odysseus" width="160">
  </picture>
</p>

# Odysseus

見積・予定の工数と実績の工数を突き合わせ、管理者や責任者が次の見積もりに生かすためのシステムです。金額（受注金額、予算、実績原価）は工数を補う目安として出します。画面はブラウザで開きます。

## 起動する

使い方に合わせて、どれか1つを選びます。どの方法でも、画面と機能は同じです。

| 方法 | 向いている場面 | データベース |
| --- | --- | --- |
| [実行ファイル](#実行ファイルで使う) | まず試す。自分の PC だけで使う | SQLite |
| [Docker（SQLite）](#docker-で使うsqlite) | Docker のあるサーバで手軽に動かす | SQLite |
| [Docker（PostgreSQL）](#docker-で使うpostgresql) | Docker のあるサーバで、データベースを PostgreSQL にする | PostgreSQL |

### 実行ファイルで使う

インストールは不要です。

1. [最新のリリース](https://github.com/landwarrior/odysseus/releases/latest)の「Assets」から、使っている PC に合うファイルをダウンロードします。

   | PC | ファイル |
   | --- | --- |
   | Windows（ほとんどの PC） | `odysseus-windows-amd64.exe` |
   | Windows（ARM 版） | `odysseus-windows-arm64.exe` |
   | Mac（Apple シリコン） | `odysseus-darwin-arm64` |
   | Mac（Intel） | `odysseus-darwin-amd64` |
   | Linux（x86-64） | `odysseus-linux-amd64` |
   | Linux（ARM64） | `odysseus-linux-arm64` |

2. 専用のフォルダを作り、その中に置きます。データが同じ場所にできるためです。
3. 実行します。Windows ではダブルクリックします。「Windows によって PC が保護されました」と出たら、「詳細情報」→「実行」を選びます。Mac と Linux では、置いたフォルダで次を実行します（ファイル名は読み替えてください）。

   ```bash
   chmod +x odysseus-linux-amd64
   ./odysseus-linux-amd64
   ```

   Mac で「開いていません」などと出て止められたら、先に `xattr -d com.apple.quarantine odysseus-darwin-arm64` を実行します。

4. ブラウザが自動で開きます。ユーザーコード `admin` と、起動した画面に出ている初期パスワードでログインし、すぐにパスワードを変更します。

起動した画面は、使っている間は開いたままにします。止めるときは Ctrl+C です。ブラウザで開くアドレスは起動のたびに変わり、起動した画面に出ます。

#### データの置き場所

初回の起動で、実行ファイルと同じ場所に `data` フォルダができます。

| ファイル | 内容 |
| --- | --- |
| `data/odysseus.db` | SQLite のデータベース。登録したデータはすべてここに入る |
| `data/session.key` | ログイン状態を守る鍵 |
| `data/initial-admin.txt` | 初期パスワード。変更すると消える |

動いている間は `odysseus.db-wal` と `odysseus.db-shm` もできます。

- **バックアップ** … Odysseus を止めてから、`data` フォルダごと写します
- **新しい版にする** … Odysseus を止め、実行ファイルだけを置き換えます。`data` フォルダはそのまま残します

### Docker で使う（SQLite）

ソースコードは不要です。次の1行で、イメージの取得から起動まで行います。

```bash
docker run -d --name odysseus --restart unless-stopped -p 8080:8080 -v odysseus-sqlite:/data ghcr.io/landwarrior/odysseus:latest
```

ログに出る初期パスワードを確認します。

```bash
docker logs odysseus
```

ブラウザで `http://<Docker を動かしている PC の IP アドレス>:8080` を開きます（同じ PC なら <http://127.0.0.1:8080>）。ユーザーコード `admin` でログインし、すぐにパスワードを変更します。

データは Docker のボリューム `odysseus-sqlite` に入り、コンテナを作り直しても残ります。

| したいこと | コマンド |
| --- | --- |
| 止める | `docker stop odysseus` |
| もう一度起動する | `docker start odysseus` |
| バックアップする | 止めてから `docker cp odysseus:/data/. ./odysseus-backup` |
| 新しい版にする | 「[Docker のイメージを新しい版にする](#docker-のイメージを新しい版にする)」を見る |

実行ファイルで使っていたデータを引き継ぐときは、`docker run` の前に「[データを移す](#データを移す)」を見てください。

### Docker で使う（PostgreSQL）

Odysseus と PostgreSQL の2つのコンテナを、Docker Compose でまとめて動かします。ソースコードは不要です。上の SQLite 版を動かしているときは、先に `docker stop odysseus` で止めます。

1. フォルダを作り、[`compose.postgres.yaml`](https://github.com/landwarrior/odysseus/releases/latest/download/compose.postgres.yaml) をダウンロードして置きます。
2. 同じフォルダに `.env` というファイルを作り、PostgreSQL のパスワードを決めて書きます。

   ```text
   POSTGRES_PASSWORD='長いパスワード'
   ```

3. そのフォルダで起動します。

   ```bash
   docker compose -f compose.postgres.yaml up -d
   ```

4. ログに出る初期パスワードを確認します。

   ```bash
   docker compose -f compose.postgres.yaml logs odysseus
   ```

開くアドレスとログインの方法は SQLite と同じです。

PostgreSQL のパスワードは初回の起動で決まり、あとから `.env` を書き換えても変わりません。SQLite で使っていたデータは自動では引き継がれません。引き継ぐときは「[データを移す](#データを移す)」を見てください。

| したいこと | コマンド |
| --- | --- |
| 止める | `docker compose -f compose.postgres.yaml down` |
| もう一度起動する | `docker compose -f compose.postgres.yaml up -d` |
| バックアップする | `docker compose -f compose.postgres.yaml exec db pg_dump -U odysseus -f /tmp/odysseus.sql odysseus` のあと `docker compose -f compose.postgres.yaml cp db:/tmp/odysseus.sql .` |
| 新しい版にする | 「[Docker のイメージを新しい版にする](#docker-のイメージを新しい版にする)」を見る |

`down` に `-v` を付けると、**データも消えます**。

### Docker のイメージを新しい版にする

新しい版が出ても、取得済みのイメージは自動では変わりません。先に、上の表の「バックアップする」を済ませておきます。登録したデータは、更新しても残ります。

SQLite 版は、イメージを取得し、コンテナを作り直します。

```bash
docker pull ghcr.io/landwarrior/odysseus:latest
docker stop odysseus
docker rm odysseus
docker run -d --name odysseus --restart unless-stopped -p 8080:8080 -v odysseus-sqlite:/data ghcr.io/landwarrior/odysseus:latest
```

PostgreSQL 版は、`compose.postgres.yaml` のあるフォルダで次を実行します。

```bash
docker compose -f compose.postgres.yaml pull
docker compose -f compose.postgres.yaml up -d
```

取得したイメージの版は、次で確かめられます。[リリース](https://github.com/landwarrior/odysseus/releases/latest)の番号と同じなら最新です。

```bash
docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' ghcr.io/landwarrior/odysseus:latest
```

### Docker で開ける範囲とポート

どちらの構成も、ファイアウォールで 8080 番を許可していれば、ほかの PC からも開けます。ポートの指定（SQLite は `docker run` の `-p`、PostgreSQL は `compose.postgres.yaml` の `ports`）で変えられます。

- **Docker を動かしている PC だけに限る** … `127.0.0.1:8080:8080`
- **8080 番が使用中** … `9000:8080` のように、左側の番号だけを変える

通信は HTTP です。社内などで公開する前に「[エンタープライズ／本番での注意](#エンタープライズ本番での注意)」を確認してください。

## データを移す

ユーザー、パスワード、案件、実績など、登録したデータをすべて引き継ぎます。Windows の実行ファイルから Linux の Docker のように、OS が違っても移せます。

どの手順も、**移行元の Odysseus を止めてから**始めます。移行元のデータは変わりません。移行先は、まだ使い始めていない状態にしておきます。移行先の Odysseus は、移行元と同じか、より新しい版にします。各手順の最初で、最新のイメージを取得します。

### SQLite から Docker の SQLite へ

移行元の `data` フォルダを、Docker を動かす PC へ写します。`data` フォルダのある場所で、「Docker で使う（SQLite）」の `docker run` の代わりに次を順に実行します。

```bash
docker pull ghcr.io/landwarrior/odysseus:latest
docker create --name odysseus --restart unless-stopped -p 8080:8080 -v odysseus-sqlite:/data ghcr.io/landwarrior/odysseus:latest
docker cp ./data/. odysseus:/data
docker run --rm --user root --entrypoint chown -v odysseus-sqlite:/data ghcr.io/landwarrior/odysseus:latest -R odysseus:odysseus /data
docker start odysseus
```

「The container name "/odysseus" is already in use」と出たら、移行先で Odysseus をすでに作っています。移行先のデータを**消してよければ**、次を実行してから、最初からやり直します。

```bash
docker rm -f odysseus
docker volume rm odysseus-sqlite
```

### SQLite から PostgreSQL へ

1. 「Docker で使う（PostgreSQL）」の手順 2 まで進め、`compose.postgres.yaml` と `.env` を用意します。
2. 移行元の `data` フォルダを、同じフォルダに写します。移行元が Docker の SQLite なら、次で取り出せます。

   ```bash
   docker stop odysseus
   docker cp odysseus:/data/. ./data
   ```

3. データを移します。

   ```bash
   docker compose -f compose.postgres.yaml pull
   docker compose -f compose.postgres.yaml stop odysseus
   docker compose -f compose.postgres.yaml run --rm --user root -v ./data:/from:ro,z odysseus migrate-data --from /from/odysseus.db
   ```

4. 「移行が終わりました」と出たら起動します。移行元と同じユーザーコードとパスワードでログインします。

   ```bash
   docker compose -f compose.postgres.yaml up -d
   ```

移行先で `admin` のパスワードを変えたか、ログアウトしたことがあるときは、使い始めているとみなし、上書きせずに止まります。移行先のデータを**消してよければ**、`docker compose -f compose.postgres.yaml down -v` のあと、手順 3 をやり直します。途中で失敗したときは、移行先のデータは変わりません。

### PostgreSQL から別の PC の PostgreSQL へ

1. 移行元で、「Docker で使う（PostgreSQL）」の表の「バックアップする」を実行し、`odysseus.sql` を作ります。
2. 移行先に `compose.postgres.yaml` と `.env` を用意し、同じフォルダに `odysseus.sql` を置きます。
3. PostgreSQL だけを起動して読み込みます。Odysseus は、読み込みが終わってから起動します。

   ```bash
   docker compose -f compose.postgres.yaml pull
   docker compose -f compose.postgres.yaml up -d --wait db
   docker compose -f compose.postgres.yaml cp odysseus.sql db:/tmp/odysseus.sql
   docker compose -f compose.postgres.yaml exec db psql -U odysseus -d odysseus -v ON_ERROR_STOP=1 -1 -f /tmp/odysseus.sql
   docker compose -f compose.postgres.yaml up -d
   ```

「already exists」と出て失敗したときは、移行先で Odysseus を一度起動しています。移行先のデータを消してよければ、`docker compose -f compose.postgres.yaml down -v` のあと、手順 3 をやり直します。

## 利用者の役割

利用者は次の役割を組み合わせます。

- **管理者** … 全案件とマスタ（人材・役割・工程・単価・祝日）を扱う。人材に「責任者」権限を付け、案件ごとの責任者を任命できる
- **責任者（人材フラグ）** … 案件の新規作成ができる。作成した案件には自分が責任者として入る。案件編集の責任者候補にも載る
- **案件の責任者（案件ごとの任命）** … その案件について、管理者と同等に編集・アサイン・予実・スケジュール割当・実績代行ができる（マスタは不可）
- **メンバー** … スケジュールの閲覧と、自分に割り当てられた案件への日次実績入力

金額の単位は円、工数の単位は分です。見積とスケジュール割当は画面では人日（0.1 刻み）、実績入力は時間表示です。1人日は 8 時間（480 分）です。

## できること

### 認証

- ログイン、ログアウト
- 自分のパスワード変更
- 初回起動時に管理者 `admin` を1人作成。初期パスワードは起動ログと `data/initial-admin.txt` に出る。ログイン後に変更するとそのファイルは消える
- 人材に設定するパスワードは仮パスワード（8 文字以上）。本人はログイン後に変更が必須
- ログインの有効期間は 24 時間（操作するたびに延びる）
- ログアウトすると、その人が開いている**すべてのブラウザ**でログアウトされる（PC とスマートフォンの両方で開いていれば、両方とも）
- 本人がパスワードを変えると、変えたブラウザ以外はログアウトされる。管理者が仮パスワードを設定したときは、その人のすべてのブラウザがログアウトされる
- ログインに続けて失敗すると、15 分間ログインできなくなる。同じ接続元から同じユーザーコードで 5 回、または同じ接続元からユーザーコードを問わず 20 回。回数はアプリを再起動すると数え直す

### ホーム

- 管理者 … 状態が進行中の案件をすべて一覧。受注金額、実績原価、粗利、予定工数、実績工数、開始・終了、編集／アサイン／予実への導線。原価（受注比）と工数（予定比）の横棒で超過を示す
- 責任者 … 担当の進行中案件を同じ予実一覧で表示し、新規作成できる。自分のアサイン案件も併記
- メンバー … 自分がアサインされている案件への実績入力への導線と、スケジュール閲覧への案内

### マスタ（管理者）

- **人材** … コード、姓、名、管理者／責任者フラグ、備考、有効／無効。一覧の氏名は姓と名を並べたフルネーム。役割は、表示日時点で有効な最新の単価の役割（同じ適用開始日なら単価が最も高いもの）
- **単価** … 人材 × 役割 × 適用開始日。円／時（請負向け）と円／月（準委任向け）。どちらか一方以上。0 円も可（未入力は未設定）。同じ組み合わせの日付は1件
- **役割** … 初期値は PG / SE / PL / PM。追加、名前の変更、有効／無効、並び替え
- **工程** … 初期の工程マスタあり。追加、名前の変更、有効／無効、並び替え

### プロジェクト

- **スケジュール（全員）** … 一覧で工程の旬割当とキャパを確認。案件スケジュールでタスクへの割り振りを確認。「実績」表示も可。工数セルの入力・保存は管理者、またはその案件の責任者
- **案件の作成（管理者または責任者権限）** … 番号、名称、受注金額、開始日、終了日、状態、責任者。工程明細は工程、開始・終了、タスクと見積工数（人日）、予算。1案件に同じ工程は1回。責任者権限の作成者は、その案件の責任者に自動登録される。責任者候補は責任者権限を持つ人材だけ
- **案件の編集・削除（管理者または案件責任者）** … 担当案件を編集・削除できる。削除はプロジェクト番号の確認入力が必要（工程・アサイン・実績も消える）。責任者の任命は責任者権限を持つ人材から選ぶ
- **人材アサイン（管理者または責任者）** … 人材を選び、担当工程・役割・単価の種類（請負／準委任）・期間を付ける。複数工程を一度に割り当て可能。予定工数は入れない。同じ工程に同じ人は1役割だけ。選べるのは、開始日時点でその役割の単価（時間または月間）がある有効な人材。両方あるときはアサインごとに選ぶ。実績原価は、準委任が今月までの月額を受注金額比で按分した額（下の「予実」）、請負が時間単価×実績工数
- 一覧は状態で絞り込み可能

### 予実（管理者または責任者）

- 案件ごとの予実画面 … 工程別・タスク別の予定／実績工数と差分、工程別の予算／実績原価をグラフで出す。差分は棒に触れると出る。人材ごとの予実は出さない（人材に予定工数はなく、比べる相手がないため）
- 準委任の原価 … 人×月の月額を1回だけ計上し、受注金額がある参画案件へ受注金額比で按分（工程には分けない）。実績原価には、今月分も日割りせず1か月分まるごと含む
- **準委任の精算は考慮しない** … 上限時間（例: 180 時間）を超えた追加や、下限時間（例: 140 時間）を下回った控除は計算せず、月額をそのまま使う。実際の支払額とは差が出ることがある
- 粗利 … 受注金額 − 実績原価。これから掛かる費用は引いていないので、最終の利益ではない
- 予定原価は扱わない … 請負は見積の時点で担当者が決まっておらず、根拠のある金額を出せないため。原価は、ホームの横棒と予実画面の推移で受注金額と比べる

### 実績

- 日付を選ぶと、アサイン中の完了前案件がプロジェクト → 工程 → タスクで並ぶ
- 1 画面でその日の実績をまとめて登録・上書き。空欄と 0 は削除と同じ
- 入力できるのは各アサインの期間内。1 日の合計は 24 時間まで
- 管理者は完了前案件のアサイン人材を選んで代行入力できる。責任者は担当案件のアサイン人材について代行できる
- Excel 出力（管理者または本人）… 表示日が含まれる月の実績を、案件別サマリとタスク別詳細の2シートでダウンロード。横軸は月初〜月末の全日。責任者の代行閲覧では使えない

### 画面まわり

- ライト／ダークのテーマ切替（利用者ごとにデータベースへ保存。待受ポートが変わっても維持される）
- 狭い画面ではハンバーガーメニューとユーザーアイコンのメニュー
- 表示言語の切替（日本語／English。ユーザーメニューとログイン画面で選ぶ。下の「表示言語」）

## 使い方の流れ（管理者）

案件の工数計画は、次の順を想定しています。

1. **プロジェクト編集** … 工程とタスクを登録し、見積工数（人日）を入れる
2. **人材アサイン** … 人材を選び、担当する工程・役割・期間を入れる（複数工程を一度に可。予定工数はここでは考えない）。ここでの期間が、スケジュールの工程キャパとフッタの全体キャパ（旬に重なるユニーク人数 × 営業日）の根拠になる。単価 0 円（OJT）のアサインはキャパと実績表示に含めない
3. **スケジュール** … 一覧で工程の旬に工数を入れて全案件の計画を立て、セル左上の工程キャパ（その工程のアサイン人数）とフッタの全体キャパと照合する。案件スケジュールでは、その工程割当をタスクへ割り振る。キャパの 80% 以上で黄、キャパ以上で赤。「実績」ボタンでメンバ入力の実績工数と割当を突き合わせて表示できる（単価 0 円の実績は除く。登録は実績画面）
4. **工程の開始・終了（任意）** … プロジェクト編集で工程の期間を入れると、スケジュール表に帯（背景色）が付く。見積や自社アサインが無く、他社担当の工程を期間だけ把握したいときにも使う

工程の開始・終了はアサインの前提ではありません。先に人を置き、あとから工程の帯を付けても構いません。人材の単価は請負なら円／時、準委任なら円／月を登録します。予実の確認や実績入力は、アサインと実績が揃ったあとに行います。

## 設定

どの方法で起動しても、同じ環境変数で変えられます。Docker では `docker run` の `-e`、または `compose.postgres.yaml` の `environment` で渡します。何も指定しなくても動きます。

| 変数                        | 既定                              | 意味                                                               |
| --------------------------- | --------------------------------- | ------------------------------------------------------------------ |
| `ODYSSEUS_HTTP_ADDR`        | `127.0.0.1:0`（空いているポート） | 待受。固定したいときだけ指定する。Docker では `0.0.0.0:8080` |
| `ODYSSEUS_DB_DRIVER`        | `sqlite`                          | `sqlite` または `postgres`                                         |
| `ODYSSEUS_DB_DSN`           | `data/odysseus.db`                | 接続文字列。PostgreSQL では必須                                    |
| `ODYSSEUS_DATA_DIR`         | 実行ファイル横の `data`           | SQLite とセッション鍵の置き場。Docker では `/data`                 |
| `ODYSSEUS_OPEN_BROWSER`     | `1`                               | `0` でブラウザを開かない                                           |
| `ODYSSEUS_STANDARD_MINUTES` | `480`                             | 1人日の分数                                                        |
| `ODYSSEUS_DEV`              | （オフ）                          | `1` で HTML/CSS を埋め込みではなくディスクから都度読む。開発用     |
| `ODYSSEUS_AUDIT_LOG`        | （オフ）                          | 監査ログの出力先。未設定なら出さない。`stderr` かファイルのパス     |

PostgreSQL は接続先を変えるだけで使えます。SQL は共通で、プレースホルダの違いだけを接続層で吸収しています。

### 監査ログ

既定では監査ログを出しません。個人の PC で試すときに、ログファイルでディスクを使わないためです。残すときだけ `ODYSSEUS_AUDIT_LOG` を指定します。起動時に開けなければ止まります。

| 値 | 動き |
| --- | --- |
| 未設定 | 出さない。ファイルも作らない |
| `stderr` | 起動している画面へ出す。追加のファイルは作らない |
| パス | そのファイルへ追記する。相対パスは実行ファイルの場所が基準。10MB を超えると古い世代へずらし、5世代まで残す |

1行が1件の JSON です。対象には ID（`target_id`）とコードまたは名前（`target`）を残します。ログインの成否と締め出し、ログアウト、パスワード変更、人材・単価・役割・工程・祝日・案件・アサイン・旬の割当の変更、実績の保存と Excel 出力、権限不足を残します。パスワード、クッキー、CSRF トークンは書きません。存在しないユーザーコードでのログイン失敗は、入力値を残さず `-` にします。書き込みに失敗したときは、起動している画面のログに出します。

```bash
# Linux / macOS
export ODYSSEUS_AUDIT_LOG=stderr
export ODYSSEUS_AUDIT_LOG=data/audit.log
```

```powershell
# Windows
$env:ODYSSEUS_AUDIT_LOG = "stderr"
$env:ODYSSEUS_AUDIT_LOG = "data/audit.log"
```

Docker でファイルに残すときは、データのボリューム内（例: `/data/audit.log`）を指定します。Unix ではログファイルを所有者だけが読める権限で作ります。Windows ではこの指定は効かず、既にあるファイルの権限も変えません。必要ならフォルダのアクセス権で制限してください。

## 表示言語

画面は日本語と英語で表示できます。ユーザーメニューの「言語」で選ぶと、その人の設定として保存されます。ログイン前の画面は、ログイン画面で選んだ言語、なければブラウザの言語設定に合わせます。どれにも合わなければ日本語です。

**登録したデータは翻訳されません。** 翻訳されるのは画面の固定の文字（ラベル、ボタン、メッセージ、案件の状態などの区分名、Excel 出力の見出し）だけです。案件名、人材名、役割名、工程名、タスク名、祝日名、備考などは、入力したとおりに表示されます。初回起動で作られる工程・役割・初期管理者の名前も登録データなので、日本語のままです。必要なら各マスタ画面で書き換えてください。起動画面のログも日本語のままです。

### 言語を追加する

1. [`internal/i18n/locales/en.json`](internal/i18n/locales/en.json) を写し、ファイル名をその言語のタグにします（例: `de.json`、`pt-BR.json`）。
2. 値（右側）だけを訳します。キー（左側）と `{name}` のような差し込みは変えません。`_name` にはその言語で書いた言語名（例: `Deutsch`）を入れます。
3. `data/locales/` に置いて Odysseus を起動し直すと、言語の選択肢に出ます。

訳していないキーは英語で表示されます。埋め込みの日本語・英語と同じ名前のファイルを置くと、その言語の文言を上書きできます。

## エンタープライズ／本番での注意

既定は「その PC のブラウザから HTTP で使う」想定です。社内サーバやインターネット向けに載せるときは、次を別途整えてください。アプリ本体には本番用のスイッチはまだありません。監査ログは既定でオフなので、残す運用なら `ODYSSEUS_AUDIT_LOG` を指定し、保管先の権限と保存期間を決めてください。

### 初期管理者パスワードの扱い

初回起動だけ、初期パスワードを起動ログと `data/initial-admin.txt` に平文で出します（Code scanning の clear-text-logging 指摘の対象）。ローカル導入の便宜用で、本番では次のように扱います。

1. 起動直後に `admin` でログインし、パスワードを変更する（変更すると `initial-admin.txt` は消える）
2. 起動ログやバックアップにパスワードが残らないよう、ログの保管先と `data` ディレクトリの権限を制限する
3. 共有のログ基盤へ stdout を流す場合は、初回起動の行を取り込まない／マスキングする

例（Linux でデータ置き場を管理者だけに読む）:

```bash
mkdir -p /var/lib/odysseus
chmod 700 /var/lib/odysseus
export ODYSSEUS_DATA_DIR=/var/lib/odysseus
export ODYSSEUS_OPEN_BROWSER=0
./odysseus
# 起動ログの初期パスワードでログイン → すぐパスワード変更
# 変更後、initial-admin.txt が消えていることを確認
ls /var/lib/odysseus
```

人材に渡す仮パスワードも画面・口頭・別チャネルで一度だけ伝え、本人に初回変更させる運用にしてください。

### Cookie の Secure 属性

セッション（`odysseus_session`）と通知（`odysseus_flash`）の Cookie は `HttpOnly` と `SameSite=Lax` を付けますが、既定が HTTP のため `Secure` は付けていません（Code scanning の cookie-secure-not-set 指摘の対象）。HTTPS で公開するときは、TLS を終端するリバースプロキシの後ろに置き、プロキシ側で `Secure` を付与する例があります。

例（nginx で TLS 終端し、下流の Set-Cookie に Secure を足す）:

```nginx
server {
    listen 443 ssl;
    server_name odysseus.example.internal;
    # ssl_certificate / ssl_certificate_key は環境に合わせて設定

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_cookie_flags ~ secure samesite=lax httponly;
    }
}
```

Odysseus 側の待受例:

```powershell
$env:ODYSSEUS_HTTP_ADDR = "127.0.0.1:8080"
$env:ODYSSEUS_OPEN_BROWSER = "0"
.\odysseus.exe
```

待受はループバックだけにし、外からは必ず HTTPS のプロキシ経由にしてください。アプリ単体で HTTPS を終端する機能はありません。

### ログイン失敗の制限とリバースプロキシ

ログイン失敗の回数は、接続元の IP アドレスごとに数えます。`X-Forwarded-For` は偽装できるため使いません。上の例のようにリバースプロキシを挟むと、アプリからは全員の接続元がプロキシ（`127.0.0.1`）に見えます。このため、利用者全体で 15 分以内に 20 回失敗すると、全員が 15 分間ログインできなくなります。

利用者が多い環境では、プロキシ側でもログイン（`POST /login`）の回数制限を設けるなどして、アプリまで失敗が届きにくいようにしてください。締め出されたときは、15 分待つか、アプリを再起動すると解除されます。

## 開発者向け

ここから先は、ソースコードを変更する人向けです。リポジトリをクローンし、[`go.mod`](go.mod) に書かれた版の Go を入れておきます。コマンドはリポジトリの根で実行します。

### air で起動する

画面や処理を直しながら、ブラウザですぐ確認する方法です。初回だけ `air` を入れます。

```powershell
go install github.com/air-verse/air@latest
```

起動します。

```powershell
air
```

`.env.air` を読み、待受を <http://127.0.0.1:8080> に固定します。ブラウザは自分で開きます。起動ログに「開発モード」と出れば設定が効いています。

- **HTML / CSS / JS** … 保存したあと、ブラウザを再読み込みするだけで反映される（`ODYSSEUS_DEV=1`）
- **Go と翻訳（`locales/*.json`）** … 保存すると `air` がビルドし直し、サーバを再起動する（数秒）

止めるときは Ctrl+C です。

### 実行ファイルをビルドする

```powershell
go build -trimpath -ldflags "-s -w" -o odysseus.exe ./cmd/odysseus
.\odysseus.exe
```

HTML、CSS、翻訳は実行ファイルに埋め込まれるので、変えたらビルドし直します。

### テストする

```powershell
go test ./...
```

PostgreSQL でもマイグレーションと SQLite からの移行を確認する場合は、空のデータベースを指す `ODYSSEUS_TEST_POSTGRES_DSN` を置いてからテストします。無ければその確認は飛ばします。

### ソースから Docker で動かす

手元のソースでイメージを作り、SQLite で動かします。ソースを変えたら、同じコマンドをもう一度実行します。

```bash
docker compose up -d --build
docker compose logs odysseus
```

データはボリューム `odysseus_data` に入ります（公開イメージの SQLite 版とは別です）。`docker compose down` で止まり、`-v` を付けると**データも消えます**。

### Vagrant で動かす

PC に Docker を入れず、VirtualBox の VM の中で上の「ソースから Docker で動かす」を試す方法です。`Vagrantfile` が、Docker 入りの AlmaLinux 10 を作ります。

```powershell
vagrant up
vagrant ssh
```

VM に入ったら、`/vagrant` に移ってから実行します。リポジトリがここに見えています。

```bash
cd /vagrant
sudo docker compose up -d --build
sudo docker compose logs odysseus
```

PC のブラウザで <http://192.168.33.10:8080> を開きます。VM は `vagrant halt` で止まり、`vagrant up` で Odysseus ごと起動します。`vagrant destroy` は、Odysseus のデータも含めて VM を消します。

### リリースする

`v1.2.3` の形のタグを push すると、GitHub Actions が次を公開します。

- リリースページ … 各 OS の実行ファイルと `compose.postgres.yaml`
- `ghcr.io/landwarrior/odysseus` … Docker イメージ（amd64 と arm64）。タグは `1.2.3`、`1.2`、`latest`
