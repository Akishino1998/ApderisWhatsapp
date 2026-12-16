# Pengelolaan gateway

## Panel admin

Panel `/admin` dinonaktifkan sampai username, hash sandi, secret TOTP, dan
allowlist IP diisi. Jalankan `go run ./cmd/admin-credentials` dari terminal
interaktif untuk membuat hash bcrypt dan secret autentikator. Simpan hasilnya
di penyimpanan rahasia. Masukkan secret ke aplikasi autentikator dengan
algoritma SHA-1, enam digit, periode 30 detik. Di berkas Compose `.env`,
apit hash bcrypt dengan tanda petik tunggal agar karakter `$` tetap utuh.

Isi `OWAFS_ADMIN_USER` dan `OWAFS_ADMIN_ALLOWED_IPS` dengan alamat atau CIDR
yang diperbolehkan, dipisahkan koma. `OWAFS_ADMIN_TRUSTED_PROXIES` hanya
berisi IP proxy langsung yang benar-benar dipercaya. Proxy tersebut harus
menambahkan IP klien di akhir `X-Forwarded-For`. Tanpa proxy tepercaya,
gateway memakai alamat koneksi langsung. Uji alamat yang diterima melalui
jalur Caddy sebelum membuka akses. Gunakan HTTPS.

Sesi admin berlaku 30 menit, terikat IP, dan hilang saat proses dimulai ulang.
Panel dan `/admin/stats` hanya menampilkan jumlah teknis. Pengguna APDERIS
tidak memperoleh sesi admin melalui JWT chat.

## Alert

Gateway memeriksa akun terputus, webhook mati, antrean lama, dan kiriman
berstatus tidak pasti setiap lima menit. Temuan dicatat sebagai log JSON.
Untuk pengiriman ke sistem monitoring, isi `OWAFS_ALERT_ENDPOINT` dengan
URL HTTPS penerima yang dipercaya. Payload hanya berisi jumlah agregat.
Kegagalan pengiriman dicatat dan diperiksa ulang pada siklus berikutnya.

## Cadangan dan latihan pemulihan

Jalankan dari direktori Compose pada host Linux. Pasang `age` terlebih dahulu.
Simpan identity dekripsi di lokasi terpisah dari VPS dan cadangan.

```bash
export OWAFS_BACKUP_RECIPIENT='age1...'
export OWAFS_BACKUP_DIR='/path/backup'
bash deployments/backup.sh
```

Cadangan menghasilkan dump PostgreSQL dan arsip media terenkripsi dengan
nama dasar yang sama. Simpan kedua berkas bersama. Media tersimpan pada volume
`media_data` dan dienkripsi menggunakan `OWAFS_MEDIA_KEY`. Kuota
`media_bytes` dihitung dari ukuran isi media per tenant. Jika kuota belum
diatur atau penuh, unduhan tetap tersedia sementara selama sumber tersedia.
Penghapusan descriptor membuat media tersimpan tidak dapat diakses. Pekerja
retensi membersihkan berkas terenkripsi yang tidak lagi dirujuk setiap menit.

Pencadangan daring berlangsung berurutan. Perubahan media selama pencadangan
dapat membuat pasangan cadangan tidak lengkap. Latihan pemulihan memeriksa
keberadaan berkas yang dirujuk dump. Untuk konsistensi penuh, gunakan snapshot
terkoordinasi pada jendela pemeliharaan.
Simpan salinan terenkripsi di luar VPS dan pantau jadwalnya. Salin konfigurasi
rahasia deployment melalui penyimpanan rahasia terpisah. Isi `OWAFS_MEDIA_KEY`
dengan 32 byte acak dalam Base64 sebelum menerima media. Tanpa nilai ini,
kunci diturunkan dari `OWAFS_APP_PASSWORD` sehingga rotasi sandi database
memutus akses descriptor lama. Rotasi kunci media memerlukan enkripsi ulang
descriptor terlebih dahulu.

```bash
export OWAFS_BACKUP_IDENTITY='/path/identity.txt'
bash deployments/restore-drill.sh /path/backup/owafs-YYYYMMDDTHHMMSSZ.age
```

Latihan memakai dump dan berkas `.media.tar.age` pendamping jika ada media
tersimpan. Latihan membuat PostgreSQL sementara tanpa jaringan dan tanpa gateway.
Kontainer sementara dibersihkan setelah latihan. Catat durasi dan verifikasi
RPO satu jam serta RTO dua jam melalui latihan di staging.

## Pemeriksaan rilis

`./tests/foundation.ps1` menjalankan build, vet, unit test, migrasi, isolasi,
gangguan basis data, dan pengujian integrasi di Compose terpisah. Untuk
pengujian kapasitas dan sesi nyata, ikuti [rencana operasional](operasional.md).
Persetujuan produksi dan nomor WhatsApp staging perlu disediakan pengelola.
