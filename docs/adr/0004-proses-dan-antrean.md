# Satu proses gateway dengan antrean persisten di PostgreSQL

Pada tahap awal, modul HTTP, koneksi WhatsApp, WebSocket, dan pekerja latar berjalan dalam satu aplikasi Go agar operasional satu VPS tetap sederhana. PostgreSQL menyimpan antrean pesan, jadwal, dan percobaan ulang webhook sehingga pekerjaan yang tertunda dapat dilanjutkan setelah proses dimulai ulang. Redis ditunda sampai ada kebutuhan terukur.

## Konsekuensi

Koneksi aktif dan indikator mengetik berada di memori proses. Sebelum menambah instance, tentukan cara menjaga agar hanya satu instance yang mengelola setiap sesi WhatsApp dan cara meneruskan peristiwa ke pengguna yang terhubung ke instance lain.
