-- Small SQL sample: schema, rows and an aggregate query.
CREATE TABLE samples (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    language TEXT NOT NULL,
    lines INTEGER DEFAULT 0,
    active BOOLEAN DEFAULT TRUE
);

INSERT INTO samples (id, name, language, lines, active) VALUES
    (1, 'sample.go', 'go', 24, TRUE),
    (2, 'sample.py', 'python', 28, TRUE),
    (3, 'sample.sh', 'shell', 18, FALSE);

SELECT language,
       COUNT(*) AS files,
       SUM(lines) AS total_lines
FROM samples
WHERE active = TRUE
GROUP BY language
ORDER BY total_lines DESC;

UPDATE samples
SET lines = lines + 1
WHERE name LIKE 'sample.%';

SELECT name, lines
FROM samples
ORDER BY name
LIMIT 5;
