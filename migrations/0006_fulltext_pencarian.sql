-- Migration 0006: indeks FULLTEXT untuk pencarian + artikel terkait.
-- Satu indeks gabungan (title, excerpt, content) di tabel posts
-- InnoDB; query MATCH(title, excerpt, content) AGAINST (... IN
-- NATURAL LANGUAGE MODE) wajib menyebut kolom persis urutan ini.
--
-- IF NOT EXISTS (ekstensi MariaDB) membuat migration aman untuk
-- database fresh maupun existing, termasuk bila indeks bernama sama
-- sudah dibuat manual sebelumnya: statement dilewati dan runner
-- tetap mencatat 0006 di schema_migrations. Bila indeks manual
-- memakai nama lain, indeks ini tetap dibuat berdampingan (MariaDB
-- mengizinkan beberapa indeks FULLTEXT) dan query memakai yang ini.
-- Catatan batas MariaDB: token di bawah innodb_ft_min_token_size
-- (default 3) dan stopword bawaan tidak masuk indeks; pencarian
-- mengatasinya dengan fallback LIKE di aplikasi.

ALTER TABLE posts ADD FULLTEXT INDEX IF NOT EXISTS ft_posts_search (title, excerpt, content);
