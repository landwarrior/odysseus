-- ログインの世代。パスワード変更やログアウトで 1 進め、それより前に発行したクッキーを使えなくする。

ALTER TABLE person ADD COLUMN session_version INTEGER NOT NULL DEFAULT 0;
