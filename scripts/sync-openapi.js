// Synchronize the public route inventory with the OpenAPI document.
// Existing detailed schemas are retained where the route is unchanged.
const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const file = path.join(root, 'docs/api/openapi.json');
const doc = JSON.parse(fs.readFileSync(file, 'utf8'));
const schemas = doc.components.schemas;
const uuid = {type: 'string', format: 'uuid'};
const string = {type: 'string'};
const date = {type: 'string', format: 'date-time'};
const ref = name => ({$ref: '#/components/schemas/' + name});
const object = (properties, required = Object.keys(properties)) => ({
    type: 'object', properties, required, additionalProperties: false,
});
Object.assign(schemas, {
    Send: {
        ...object({conversation_id: uuid, type: {type: 'string', enum: ['text', 'forward']},
            text: string, reply_to: uuid, forward_from: uuid, send_at: date}, ['conversation_id', 'type']),
        oneOf: [
            {properties: {type: {enum: ['text']}}, required: ['text'], not: {required: ['forward_from']}},
            {properties: {type: {enum: ['forward']}}, required: ['forward_from'],
                not: {anyOf: [{required: ['text']}, {required: ['reply_to']}, {required: ['send_at']}]}},
        ],
    },
    Message: object({message_id: uuid, conversation_id: uuid, text: string,
        direction: {type: 'string', enum: ['inbound', 'outbound']},
        source: {type: 'string', enum: ['apderis', 'whatsapp']}, status: string,
        business_at: date, content_kind: string, viewed: {type: 'boolean'},
        reply_to: uuid, forward_from: uuid, reaction: string, can_modify: {type: 'boolean'}},
        ['message_id', 'conversation_id', 'text', 'direction', 'source', 'status', 'business_at', 'content_kind']),
    Messages: {type: 'array', items: ref('Message')},
    Read: object({message_ids: {type: 'array', items: uuid, minItems: 1}}),
    ReadState: object({viewed: {type: 'boolean'}}),
    Ticket: object({ticket: string}),
    MessageAction: object({kind: {type: 'string', enum: ['edit', 'revoke', 'reaction']}, text: string}, ['kind', 'text']),
    ActionAccepted: object({action_id: uuid}),
    ActionState: object({status: string}),
    BrowserConfig: object({public_key: string, origins: {type: 'array', items: string}, introspection_url: string},
        ['public_key', 'origins']),
    WebhookConfig: object({url: string}),
    DispatchConfig: object({authorization_url: string}),
    Dispatch: object({dispatch_ref: uuid, recipient: string, text: string,
        category: {type: 'string', enum: ['transaction', 'invoice', 'reminder', 'campaign']},
        send_at: date, expires_at: date}, ['dispatch_ref', 'recipient', 'text', 'category']),
    AccountSelection: object({version: {type: 'integer', minimum: 1}, requested_by: string,
        account_ids: {type: 'array', items: uuid, minItems: 1, maxItems: 1000}}),
    Revocation: object({user_ref: string, min_version: {type: 'integer', minimum: 1}}),
    Saved: object({status: string}),
    Conversation: object({conversation_id: uuid, peer: string, is_group: {type: 'boolean'},
        last_message_at: date, unread_count: {type: 'integer', minimum: 0}}),
    Conversations: {type: 'array', items: ref('Conversation')},
    Event: object({event_id: uuid, type: string, occurred_at: date, data: {type: 'object', additionalProperties: true}}),
    Changes: object({events: {type: 'array', items: ref('Event')}, cursor: string}),
    Identity: object({phone_e164: string}),
    Endpoint: object({endpoint_id: string}),
    NotificationAccepted: object({message_id: uuid}),
    Disconnected: object({state: {type: 'string', enum: ['logged_out']}}),
    Application: object({application_id: uuid}),
    AccountList: {type: 'array', items: object({id: uuid, ownership_state: string, connection_state: string,
        phone_e164: {type: 'string', nullable: true}, is_primary: {type: 'boolean'}})},
    Accepted: object({message_id: uuid, status: string}),
});
const old = doc.paths;
const renamed = {
    '/accounts/{account}/conversations/{chat}/messages': '/accounts/{account}/conversations/{conversation}/messages',
    '/accounts/{account}/conversations/{chat}/read': '/accounts/{account}/conversations/{conversation}/read',
    '/accounts/{account}/media/{media}': '/accounts/{account}/media/{message}',
    '/accounts/{account}/disconnect': '/tenants/{tenant}/accounts/{account}/disconnect',
};
const previous = {};
for (const [key, value] of Object.entries(old)) previous[renamed[key] || key] = value;
const definitions = [
    ['get', '/application', 'applicationInfo'],
    ['put', '/tenants/by-external-id/{external_id}', 'upsertTenant'],
    ['get', '/tenants/{tenant}', 'getTenant'],
    ['put', '/tenants/{tenant}/entitlements', 'setEntitlements'],
    ['post', '/tenants/{tenant}/accounts', 'reserveAccount'],
    ['get', '/tenants/{tenant}/accounts', 'listAccounts'],
    ['put', '/tenants/{tenant}/account-selection', 'selectAccounts', 'AccountSelection', 'Saved'],
    ['post', '/tenants/{tenant}/revocations', 'revokeAccess', 'Revocation', 'Saved'],
    ['post', '/tenants/{tenant}/accounts/{account}/pairings', 'startBackendPairing'],
    ['get', '/tenants/{tenant}/accounts/{account}/pairings/{pairing}', 'getBackendPairing'],
    ['post', '/tenants/{tenant}/accounts/{account}/disconnect', 'disconnectAccount'],
    ['put', '/browser-config', 'configureBrowser', 'BrowserConfig', 'Saved'],
    ['put', '/webhook-config', 'configureWebhook', 'WebhookConfig', null],
    ['put', '/dispatch-config', 'configureDispatch', 'DispatchConfig', 'Saved'],
    ['post', '/tenants/{tenant}/accounts/{account}/notifications', 'queueNotification', 'Dispatch'],
    ['get', '/tenants/{tenant}/accounts/{account}/conversations/{conversation}/identity', 'conversationIdentity'],
    ['post', '/webhook-deliveries/{event}/retry', 'retryWebhook', null, 'Saved'],
    ['get', '/accounts/{account}/conversations', 'conversations'],
    ['get', '/accounts/{account}/conversations/{conversation}/messages', 'history'],
    ['put', '/accounts/{account}/conversations/{conversation}/read', 'viewMessages', 'Read', 'ReadState'],
    ['post', '/accounts/{account}/messages', 'sendMessage', 'Send', 'Accepted'],
    ['get', '/accounts/{account}/messages/{message}', 'getMessage'],
    ['post', '/accounts/{account}/messages/{message}/cancel', 'cancelMessage'],
    ['post', '/accounts/{account}/messages/{message}/actions', 'queueAction', 'MessageAction', 'ActionAccepted'],
    ['get', '/accounts/{account}/message-actions/{action}', 'actionStatus', null, 'ActionState'],
    ['get', '/accounts/{account}/media/{message}', 'downloadMedia'],
    ['get', '/accounts/{account}/search', 'searchMessages'],
    ['get', '/accounts/{account}/changes', 'getChanges'],
    ['post', '/realtime/tickets', 'issueTicket', null, 'Ticket'],
    ['get', '/realtime', 'realtime'],
];
const summaries = {
    applicationInfo: 'Informasi aplikasi terhubung',
    selectAccounts: 'Pilih akun setelah perubahan kuota',
    revokeAccess: 'Cabut akses pengguna',
    disconnectAccount: 'Putuskan sesi akun',
    configureBrowser: 'Atur JWT dan origin browser',
    configureWebhook: 'Atur tujuan webhook',
    configureDispatch: 'Atur pemeriksaan notifikasi bisnis',
    queueNotification: 'Antrekan notifikasi bisnis',
    conversationIdentity: 'Ambil identitas kontak percakapan',
    retryWebhook: 'Ulangi pengiriman webhook',
    viewMessages: 'Catat pesan yang dilihat',
    queueAction: 'Antrekan edit, hapus, atau reaksi',
    actionStatus: 'Periksa status tindakan pesan',
};
const content = schema => ({'application/json': {schema: ref(schema)}});
const paths = {};
for (const [method, route, operationId, input, output] of definitions) {
    const backend = !route.startsWith('/accounts/') && !route.startsWith('/realtime');
    let op = previous[route]?.[method];
    if (!op) {
        const status = input && ['Send', 'MessageAction', 'Dispatch'].includes(input) ? '202' : operationId === 'issueTicket' ? '201' : '200';
        op = {operationId, summary: operationId, responses: {[status]: {description: 'Berhasil'},
            default: {description: 'Kesalahan', content: content('Error')}}};
    }
    op.operationId = operationId;
    if (summaries[operationId]) op.summary = summaries[operationId];
    const tag = route.startsWith('/accounts/') ? 'Percakapan' :
        route.startsWith('/realtime') ? 'Realtime' :
        route.endsWith('/notifications') ? 'Notifikasi' :
        route.startsWith('/tenants/') ? 'Tenant dan akun' : 'Konfigurasi';
    op.tags = [tag];
    op.security = route === '/realtime' ? [] : [{[backend ? 'AppKey' : 'UserJWT']: []}];
    const params = [...route.matchAll(/\{([^}]+)\}/g)].map(m => ({
        name: m[1], in: 'path', required: true, schema: m[1] === 'external_id' ? string : uuid,
    }));
    const idempotent = ['sendMessage', 'queueAction', 'startBackendPairing', 'reserveAccount'].includes(operationId);
    if (idempotent) params.push({name: 'Idempotency-Key', in: 'header', required: true,
        schema: {type: 'string', minLength: 1, maxLength: 128}});
    if (operationId === 'getBackendPairing') params.push({name: 'X-Requested-By', in: 'header', required: true, schema: string});
    if (operationId === 'disconnectAccount') params.push({name: 'X-Requested-By', in: 'header', required: true, schema: string});
    const queries = {history: [['before', date]], searchMessages: [['q', string], ['actor', string], ['from', date], ['to', date]],
        getChanges: [['cursor', string]]};
    for (const [name, schema] of queries[operationId] || []) params.push({name, in: 'query', required: name === 'q', schema});
    if (params.length) op.parameters = params;
    else delete op.parameters;
    if (input) op.requestBody = {required: true, content: content(input)};
    const responseSchemas = {applicationInfo: 'Application', listAccounts: 'AccountList', cancelMessage: 'Saved',
        conversations: 'Conversations', history: 'Messages', getMessage: 'Message',
        searchMessages: 'Messages', getChanges: 'Changes', conversationIdentity: 'Identity',
        configureWebhook: 'Endpoint', queueNotification: 'NotificationAccepted', disconnectAccount: 'Disconnected'};
    const responseSchema = responseSchemas[operationId] || output;
    if (responseSchema) {
        const success = Object.keys(op.responses).find(k => /^2/.test(k)) || '200';
        op.responses[success] = {description: 'Berhasil', content: content(responseSchema)};
    }
    if (operationId === 'issueTicket' || operationId === 'queueNotification') {
        const success = operationId === 'issueTicket' ? '201' : '202';
        const schema = operationId === 'issueTicket' ? 'Ticket' : 'NotificationAccepted';
        op.responses = {[success]: {description: 'Berhasil', content: content(schema)},
            default: {description: 'Kesalahan', content: content('Error')}};
    }
    if (route === '/realtime') {
        op.description = 'Gunakan klien WebSocket. Buat tiket melalui POST /realtime/tickets, lalu kirim tiket pada frame autentikasi pertama. Try it out HTTP tidak membuka koneksi WebSocket.';
        op.responses = {'101': {description: 'WebSocket. Kirim tiket pada frame autentikasi pertama.'}};
    }
    (paths[route] ||= {})[method] = op;
}
doc.info.version = '1.0.0';
doc.servers = [{url: '/v1'}];
doc.info.description = 'API gateway. Backend memakai X-API-Key dan browser memakai JWT berlingkup akun. WebSocket memakai tiket sekali pakai.';
doc.tags = ['Konfigurasi', 'Tenant dan akun', 'Percakapan', 'Notifikasi', 'Realtime'].map(name => ({name}));
doc.paths = paths;
// Keep the contract inventory aligned with the registered public routes.
const sourceDir = path.join(root, 'internal/httpapi');
const actual = new Set();
for (const name of fs.readdirSync(sourceDir).filter(n => n.endsWith('.go') && !n.endsWith('_test.go'))) {
    const source = fs.readFileSync(path.join(sourceDir, name), 'utf8');
    for (const match of source.matchAll(/\br\.(Get|Post|Put|Patch|Delete)\("\/v1([^"]+)"/g)) {
        actual.add(match[1].toLowerCase() + ' ' + match[2]);
    }
}
const documented = new Set(definitions.map(([method, route]) => method + ' ' + route));
if ([...actual].some(route => !documented.has(route)) || [...documented].some(route => !actual.has(route))) {
    throw new Error('Rute OpenAPI berbeda dari router: ' + JSON.stringify({
        missing: [...actual].filter(r => !documented.has(r)), extra: [...documented].filter(r => !actual.has(r)),
    }));
}
const result = JSON.stringify(doc, null, 2) + '\n';
if (process.argv.includes('--check')) {
    if (fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n') !== result) {
        console.error('OpenAPI perlu disinkronkan. Jalankan node scripts/sync-openapi.js');
        process.exitCode = 1;
    }
} else fs.writeFileSync(file, result);
