CREATE TABLE posts (
  id bigserial PRIMARY KEY,
  title varchar(255) NOT NULL,
  body text NOT NULL,
  created_at timestamp(0) NULL,
  updated_at timestamp(0) NULL
);
INSERT INTO posts (title, body, created_at, updated_at)
SELECT 'Post number ' || i,
       repeat('Lorem ipsum dolor sit amet, consectetur adipiscing elit. ', 4),
       timestamp '2026-01-01 00:00:00' + i * interval '1 hour',
       timestamp '2026-01-01 00:00:00' + i * interval '1 hour'
FROM generate_series(1, 1000) AS i;
