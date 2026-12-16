-- name: GetConversationIdentity :one
SELECT chat_jid, is_group FROM gateway.conversations
WHERE application_id = $1 AND tenant_id = $2 AND account_id = $3 AND id = $4;
