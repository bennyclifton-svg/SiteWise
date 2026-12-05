-- A chat's own name, typed by its user in the left nav (owner, 5 December
-- 2026). Null shows the chat's first message, as before.
ALTER TABLE chat_conversations
 ADD COLUMN title text CHECK (title IS NULL OR length(title) BETWEEN 1 AND 120);
