CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;
CREATE INDEX message_text_search ON gateway.messages USING gin (lower(body) public.gin_trgm_ops)
    WHERE content_kind='text';
CREATE INDEX conversation_peer_search ON gateway.conversations USING gin (lower(chat_jid) public.gin_trgm_ops);
CREATE INDEX message_actor_time ON gateway.messages(application_id,tenant_id,account_id,actor_ref,business_at DESC);
