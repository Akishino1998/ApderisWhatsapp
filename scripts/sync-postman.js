// Generate a local-only collection from the public OpenAPI contract.
const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const spec = JSON.parse(fs.readFileSync(path.join(root, 'docs/api/openapi.json'), 'utf8'));
const target = path.join(root, 'docs/api/owafs.postman_collection.json');
const samples = {
    upsertTenant: {name: 'Toko Uji'},
    setEntitlements: {version: 1, max_accounts: 1, effective_at: '{{effectiveAt}}'},
    reserveAccount: {requested_by: '{{user}}'},
    selectAccounts: {version: 2, requested_by: '{{user}}', account_ids: ['{{account}}']},
    revokeAccess: {user_ref: '{{user}}', min_version: 2},
    startBackendPairing: {requested_by: '{{user}}', method: 'qr'},
    configureBrowser: {public_key: '{{publicKey}}', origins: ['{{origin}}'], introspection_url: '{{introspectionUrl}}'},
    configureWebhook: {url: '{{webhookUrl}}'},
    configureDispatch: {authorization_url: '{{dispatchUrl}}'},
    queueNotification: {dispatch_ref: '{{dispatch}}', recipient: '{{phone}}', text: 'Notifikasi uji', category: 'transaction'},
    viewMessages: {message_ids: ['{{message}}']},
    sendMessage: {conversation_id: '{{conversation}}', type: 'text', text: 'Pesan uji'},
    queueAction: {kind: 'reaction', text: '👍'},
};
const variables = new Set(['baseUrl', 'appKey', 'jwt', 'idempotencyKey']);
const groups = {Backend: [], Inbox: []};
for (const [route, methods] of Object.entries(spec.paths)) {
    if (route === '/realtime') continue;
    for (const [method, op] of Object.entries(methods)) {
        const backend = Boolean(op.security?.some(s => 'AppKey' in s));
        const headers = [{key: backend ? 'X-API-Key' : 'Authorization', value: backend ? '{{appKey}}' : 'Bearer {{jwt}}'}];
        const url = '{{baseUrl}}' + route.replace(/\{([^}]+)\}/g, (_, name) => {
            variables.add(name);
            return '{{' + name + '}}';
        });
        const query = [];
        for (const p of op.parameters || []) {
            if (p.in === 'header') {
                const variable = p.name === 'Idempotency-Key' ? 'idempotencyKey' : 'user';
                variables.add(variable);
                headers.push({key: p.name, value: '{{' + variable + '}}'});
            }
            if (p.in === 'query') {
                variables.add(p.name);
                query.push(encodeURIComponent(p.name) + '={{' + p.name + '}}');
            }
        }
        const request = {method: method.toUpperCase(), header: headers, url: url + (query.length ? '?' + query.join('&') : '')};
        if (op.requestBody) {
            headers.push({key: 'Content-Type', value: 'application/json'});
            request.body = {mode: 'raw', raw: JSON.stringify(samples[op.operationId] || {}, null, 2),
                options: {raw: {language: 'json'}}};
        }
        groups[backend ? 'Backend' : 'Inbox'].push({name: op.operationId, request});
    }
}
const collection = {
    info: {name: 'OWAFS Gateway v1', schema: 'https://schema.getpostman.com/json/collection/v2.1.0/collection.json'},
    item: Object.entries(groups).map(([name, item]) => ({name, item})),
    variable: [...variables].sort().map(key => ({key, value: key === 'baseUrl' ? 'http://127.0.0.1:8080/v1' : ''})),
};
const result = JSON.stringify(collection, null, 2) + '\n';
if (process.argv.includes('--check')) {
    if (fs.readFileSync(target, 'utf8').replace(/\r\n/g, '\n') !== result) {
        console.error('Postman perlu disinkronkan. Jalankan node scripts/sync-postman.js');
        process.exitCode = 1;
    }
} else fs.writeFileSync(target, result);
