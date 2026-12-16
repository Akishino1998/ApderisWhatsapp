# Keandalan pengiriman

Pesan teks dapat dijadwalkan dengan `send_at` RFC 3339 pada
`POST /v1/accounts/{account}/messages`. Waktu berlaku 15 menit sejak waktu
kirim yang direncanakan. Pengiriman terjadwal memerlukan callback pemeriksaan
izin. Gateway memeriksa kembali versi izin, akun, dan callback sebelum mengirim.

`POST /v1/accounts/{account}/messages/{message}/cancel` membatalkan pesan
milik pengguna yang masih mengantre atau terjadwal. Pesan yang sudah mulai
dikirim tidak dapat dibatalkan melalui rute ini. Bila hasil pengiriman belum
diketahui, status menjadi `unknown` dan tidak dikirim ulang otomatis.
Konfirmasi WhatsApp atau salinan pesan keluar dapat merekonsiliasi status.

## Webhook

Atur `PUT /v1/webhook-config` dengan JSON `{"url":"https://…/api/whatsapp-gateway/events"}`
dan API key backend. Respons memuat `endpoint_id`. Simpan ID itu di
`WHATSAPP_GATEWAY_WEBHOOK_ENDPOINT_ID` bersama ID aplikasi dalam
`WHATSAPP_GATEWAY_APPLICATION_ID`. URL kosong menonaktifkan tujuan.
Penggantian tujuan membatalkan pengiriman lama yang belum selesai.

Kunci penandatangan tujuan adalah HMAC-SHA256 atas `webhook:<endpoint_id>`
dengan kunci hash SHA-256 biner API key aplikasi. Tanda tangan
`X-OWAFS-Signature` memakai kunci turunan tersebut atas
`timestamp + "." + body`. Event memiliki ID tetap saat dicoba ulang.
Penerima menyimpan ID unik sebelum mengembalikan 2xx. Gateway mencoba ulang
hingga 12 kali dengan jeda bertambah. Pengiriman mati dapat diantrekan kembali
melalui `POST /v1/webhook-deliveries/{event}/retry` selama tujuan masih aktif.

Isi pesan tidak disertakan dalam webhook. APDERIS menyimpan metadata event
di `whatsapp_gateway_events` setelah memeriksa tanda tangan dan pemetaan akun.
