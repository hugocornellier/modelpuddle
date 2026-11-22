CREATE TABLE challenge_tags (
    challenge_id TEXT NOT NULL REFERENCES challenges(id),
    tag TEXT NOT NULL,
    PRIMARY KEY(challenge_id, tag)
);
