CREATE TABLE lessons (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    title      text        NOT NULL,
    content    text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX lessons_created_at_idx ON lessons (created_at DESC, id);

CREATE TABLE quizzes (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    lesson_id           uuid        NOT NULL REFERENCES lessons (id) ON DELETE CASCADE,
    status              text        NOT NULL CHECK (status IN ('pending', 'ready', 'failed')),
    error               text,
    model               text        NOT NULL DEFAULT '',
    requested_questions integer     NOT NULL CHECK (requested_questions BETWEEN 3 AND 10),
    created_at          timestamptz NOT NULL DEFAULT now(),
    -- the error text exists exactly when the quiz failed
    CONSTRAINT quizzes_error_iff_failed CHECK ((status = 'failed') = (error IS NOT NULL))
);

CREATE INDEX quizzes_lesson_created_idx ON quizzes (lesson_id, created_at DESC, id DESC);
CREATE INDEX quizzes_pending_idx ON quizzes (id) WHERE status = 'pending';

CREATE TABLE questions (
    id            uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    quiz_id       uuid     NOT NULL REFERENCES quizzes (id) ON DELETE CASCADE,
    position      integer  NOT NULL CHECK (position >= 0),
    prompt        text     NOT NULL CHECK (btrim(prompt) <> ''),
    options       text[]   NOT NULL CHECK (cardinality(options) = 4),
    correct_index smallint NOT NULL CHECK (correct_index BETWEEN 0 AND 3),
    explanation   text     NOT NULL CHECK (btrim(explanation) <> ''),
    UNIQUE (quiz_id, position)
);

CREATE TABLE attempts (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    quiz_id    uuid        NOT NULL REFERENCES quizzes (id) ON DELETE CASCADE,
    score      integer     NOT NULL CHECK (score >= 0),
    total      integer     NOT NULL CHECK (total >= score),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX attempts_quiz_idx ON attempts (quiz_id);

CREATE TABLE attempt_answers (
    attempt_id     uuid     NOT NULL REFERENCES attempts (id) ON DELETE CASCADE,
    question_id    uuid     NOT NULL REFERENCES questions (id) ON DELETE CASCADE,
    selected_index smallint NOT NULL CHECK (selected_index BETWEEN 0 AND 3),
    PRIMARY KEY (attempt_id, question_id)
);
