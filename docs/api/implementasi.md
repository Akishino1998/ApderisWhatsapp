# API yang tersedia

Basis REST adalah `/v1`. API key dipakai backend aplikasi. JWT berlingkup
akun dipakai browser. Kontrak awal tersedia di [OpenAPI](openapi.json) dan
masih berupa draf. Daftar berikut mencatat rute implementasi saat ini.

| Metode | Rute | Akses |
|---|---|---|
| GET | /application | Backend |
| PUT | /tenants/by-external-id/{external_id} | Backend |
| GET | /tenants/{tenant} | Backend |
| PUT | /tenants/{tenant}/entitlements | Backend |
| POST, GET | /tenants/{tenant}/accounts | Backend |
| PUT | /tenants/{tenant}/account-selection | Backend |
| POST | /tenants/{tenant}/revocations | Backend |
| POST | /tenants/{tenant}/accounts/{account}/pairings | Backend |
| GET | /tenants/{tenant}/accounts/{account}/pairings/{pairing} | Backend |
| POST | /tenants/{tenant}/accounts/{account}/disconnect | Backend |
| PUT | /browser-config | Backend |
| PUT | /webhook-config | Backend |
| PUT | /dispatch-config | Backend |
| POST | /tenants/{tenant}/accounts/{account}/notifications | Backend |
| GET | /tenants/{tenant}/accounts/{account}/conversations/{conversation}/identity | Backend |
| POST | /webhook-deliveries/{event}/retry | Backend |
| GET | /accounts/{account}/conversations | JWT |
| GET | /accounts/{account}/conversations/{conversation}/messages | JWT |
| PUT | /accounts/{account}/conversations/{conversation}/read | JWT |
| POST | /accounts/{account}/messages | JWT |
| GET | /accounts/{account}/messages/{message} | JWT |
| POST | /accounts/{account}/messages/{message}/cancel | JWT |
| GET | /accounts/{account}/media/{message} | JWT |
| GET | /accounts/{account}/search | JWT |
| GET | /accounts/{account}/changes | JWT |
| POST | /realtime/tickets | JWT |
| GET | /realtime | WebSocket dengan tiket sekali pakai |

Lihat [keandalan pengiriman](../keandalan-pengiriman.md) dan
[privasi pesan](../privasi-pesan.md) untuk perilaku antrean dan media.

Pengiriman teks menerima `reply_to` opsional berisi UUID pesan teks terkirim
atau diterima dalam percakapan yang sama. Gunakan kembali `Idempotency-Key`
ketika mengulang permintaan. Pekerja membatalkan balasan jika pesan rujukan
sudah dihapus atau kedaluwarsa sebelum dikirim.
