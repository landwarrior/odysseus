-- 画面の表示言語。言語タグ（ja、en など）。空はブラウザの設定に合わせる。

ALTER TABLE person ADD COLUMN language TEXT NOT NULL DEFAULT '';
