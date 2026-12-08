-- Skema Basis Data Relasional Simpur Melayani (SQLite 3, PRD Bab 12)
-- Mendukung 6 status baku, riwayat audit, unggahan file privat, dan sesi server-side.

PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE COLLATE NOCASE,
    full_name     TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('resident', 'village_officer')),
    area_note     TEXT NOT NULL DEFAULT '',
    is_demo       INTEGER NOT NULL DEFAULT 0 CHECK (is_demo IN (0, 1)),
    created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    id          TEXT PRIMARY KEY,
    token_hash  TEXT NOT NULL UNIQUE,
    user_id     TEXT NOT NULL,
    csrf_token  TEXT NOT NULL,
    expires_at  TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS letter_types (
    id                    TEXT PRIMARY KEY,
    code                  TEXT NOT NULL UNIQUE COLLATE NOCASE,
    name                  TEXT NOT NULL,
    priority              TEXT NOT NULL CHECK (priority IN ('P0', 'P1', 'P2')),
    priority_label        TEXT NOT NULL,
    description           TEXT NOT NULL,
    usage_text            TEXT NOT NULL,
    instructions          TEXT NOT NULL,
    requirements_json     TEXT NOT NULL,
    form_fields_json      TEXT NOT NULL,
    attachment_slots_json TEXT NOT NULL,
    is_active             INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    sort_order            INTEGER NOT NULL DEFAULT 0,
    updated_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS app_sequences (
    seq_key    TEXT PRIMARY KEY,
    last_value INTEGER NOT NULL CHECK (last_value >= 0)
);

CREATE TABLE IF NOT EXISTS applications (
    id                 TEXT PRIMARY KEY,
    application_number TEXT NOT NULL UNIQUE,
    user_id            TEXT NOT NULL,
    letter_type_id     TEXT NOT NULL,
    form_data_json     TEXT NOT NULL,
    applicant_name     TEXT NOT NULL,
    purpose            TEXT NOT NULL,
    status             TEXT NOT NULL CHECK (status IN (
                           'Diajukan',
                           'Perlu Perbaikan',
                           'Terverifikasi',
                           'Diproses',
                           'Siap Diambil',
                           'Selesai'
                       )),
    correction_note    TEXT NOT NULL DEFAULT '',
    submitted_at       TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    completed_at       TEXT,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT,
    FOREIGN KEY (letter_type_id) REFERENCES letter_types(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_applications_user_id ON applications(user_id);
CREATE INDEX IF NOT EXISTS idx_applications_status ON applications(status);
CREATE INDEX IF NOT EXISTS idx_applications_letter_type ON applications(letter_type_id);
CREATE INDEX IF NOT EXISTS idx_applications_submitted_at ON applications(submitted_at DESC);

CREATE TABLE IF NOT EXISTS attachments (
    id               TEXT PRIMARY KEY,
    application_id   TEXT NOT NULL,
    slot_key         TEXT NOT NULL,
    requirement_name TEXT NOT NULL,
    file_name        TEXT NOT NULL,
    stored_name      TEXT NOT NULL UNIQUE,
    file_type        TEXT NOT NULL,
    file_size        INTEGER NOT NULL CHECK (file_size > 0),
    verified         INTEGER NOT NULL DEFAULT 0 CHECK (verified IN (0, 1)),
    uploaded_at      TEXT NOT NULL,
    FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_attachments_app_id ON attachments(application_id);

CREATE TABLE IF NOT EXISTS status_history (
    id              TEXT PRIMARY KEY,
    application_id  TEXT NOT NULL,
    previous_status TEXT NOT NULL DEFAULT '',
    new_status      TEXT NOT NULL CHECK (new_status IN (
                        'Diajukan',
                        'Perlu Perbaikan',
                        'Terverifikasi',
                        'Diproses',
                        'Siap Diambil',
                        'Selesai'
                    )),
    changed_by      TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE,
    FOREIGN KEY (changed_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_status_history_app_id ON status_history(application_id, created_at DESC);
