-- Small production SQL fixture.
/* Multi-line
   comment with keywords: SELECT FROM WHERE */
CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  name VARCHAR(64) NOT NULL,
  active BOOLEAN DEFAULT TRUE,
  balance NUMERIC(10, 2)
);

INSERT INTO users (id, name, active, balance)
VALUES (1, 'Alice', TRUE, 12.50);

SELECT id, name, balance
FROM users
WHERE active = TRUE AND balance > 10
ORDER BY name
LIMIT 5;
