-- The models an org's owner picked on the Account page, as OpenRouter
-- names them. Null is the server's default. They are read only while the
-- server sends its model calls through OpenRouter.
ALTER TABLE orgs
 ADD COLUMN chat_model text CHECK (chat_model IS NULL OR length(chat_model) BETWEEN 3 AND 120),
 ADD COLUMN tender_model text CHECK (tender_model IS NULL OR length(tender_model) BETWEEN 3 AND 120);
