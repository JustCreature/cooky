-- What was said to the assistant. It needs the last messages as context, and a Telegram bot cannot read old ones.
CREATE TABLE chat_messages (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id         INTEGER NOT NULL, -- from Telegram; 0 is the voice control in the kitchen
    role            TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    text            TEXT NOT NULL,
    created_at      DATETIME NOT NULL
);
CREATE INDEX idx_chat_messages ON chat_messages(chat_id, id);
