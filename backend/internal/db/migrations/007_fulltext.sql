-- 迭代 6：关键字召回。ngram 分词的全文索引，适合中文。
-- 存量切片由 MySQL 在 ALTER 内自动建索引，无需重建已有向量。

ALTER TABLE kb_chunks ADD FULLTEXT KEY ft_kb_chunks_content (content) WITH PARSER ngram;
