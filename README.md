# OWAFS WhatsApp Gateway

Panduan VPS dengan Caddy, HTTPS dan TLS PostgreSQL tersedia di
[Deploy VPS](docs/deploy-vps.md).

Gateway menyediakan pairing melalui backend, percakapan, antrean pengiriman dan integrasi APDERISv2. Docker Compose menjalankan PostgreSQL, migrasi Flyway, penyiapan akun database, lalu gateway. Lihat [status implementasi](docs/status-implementasi.md) untuk batas pengujian dan kesiapan rilis.

Dokumentasi API interaktif tersedia di `http://127.0.0.1:8080/docs` ketika
gateway lokal berjalan. Halaman ini menampilkan OpenAPI dan menyediakan
otorisasi serta fitur **Try it out**. Gunakan kredensial dan akun uji karena
permintaan dapat mengubah data atau mengirim pesan. Halaman dokumentasi
bersifat publik pada gateway. Batasi akses melalui reverse proxy jika diperlukan.

## Penyimpanan sesi WhatsApp

Migrasi V5 membuat skema `whatsmeow` dan tabel penghubung akun di `gateway`. Saat gateway mulai, whatsmeow menyiapkan atau memperbarui tabelnya di skema tersebut. Proses ini memakai kunci advisory PostgreSQL untuk mencegah dua gateway menjalankan pembaruan skema bersamaan. Akun database gateway mendapat izin membuat tabel di skema `whatsmeow`.

Kunci sesi disimpan oleh whatsmeow di PostgreSQL. Cadangkan database secara terenkripsi dan batasi akses ke database serta cadangannya. Jangan menyalin isi tabel sesi ke log. Saat memperbarui versi whatsmeow, cadangkan database sebelum memulai gateway dengan versi baru.

Gateway memuat klien melalui relasi aplikasi, tenant dan akun aktif. Pengujian otomatis memakai perangkat sintetis tanpa menghubungi WhatsApp.

Gateway memerlukan PostgreSQL saat mulai untuk menyiapkan skema whatsmeow. Jika penyiapan gagal, gateway berhenti. Setelah berjalan, pemeriksaan kesiapan juga memeriksa akses ke tabel sesi. Alur pairing berikutnya perlu menangani perangkat yang sudah tersimpan jika pengaitan ke akun gagal.

## Pairing melalui backend

Backend APDERIS memeriksa akses toko dan izin pengelola WhatsApp sebelum meminta reservasi atau pairing. API key tetap di server. Setelah reservasi dibuat, kirim POST ke `/v1/tenants/{tenant}/accounts/{account}/pairings` dengan header `X-API-Key` dan `Idempotency-Key`. Badan JSON memuat `requested_by` dan `method` bernilai `qr` atau `code`. Untuk `code`, sertakan `phone` dalam format E.164, misalnya `+12025550123`.

Respons 202 memuat `pairing_id` dan `expires_at`. Baca `/v1/tenants/{tenant}/accounts/{account}/pairings/{pairing_id}` dengan header API key dan `X-Requested-By` yang sama. Status `qr` memuat data mentah untuk dirender sebagai QR, sedangkan `code` memuat kode tautan. Tampilkan hanya kepada peminta yang berizin. Jangan simpan atau catat nilai tersebut. Status akhir berupa `completed`, `failed` atau `expired`.

Pairing berlaku paling lama 150 detik dan tidak melampaui masa reservasi. Pengulangan dengan kunci yang sama memakai sesi pairing yang sama selama reservasi masih menunggu. Pairing berjalan di memori satu gateway. Setelah restart, buat pairing baru jika reservasi masih berlaku. Endpoint browser dengan JWT dan WebSocket dijadwalkan pada Tahap 3. Pengujian dengan nomor WhatsApp nyata masih memerlukan nomor uji khusus.

## Database lokal

Jalankan Docker Desktop dengan container Linux dan Compose v2 atau lebih baru. Jalankan semua perintah dari akar proyek. Jika `.env` sudah tersedia dan berisi kata sandi, langsung jalankan Compose. Untuk instalasi baru, buat `.env` dengan PowerShell 7.2+:

```powershell
if (!(Test-Path .env)) {
    Get-Content .env.example | ForEach-Object {
        if ($_ -match '^OWAFS_(DB|APP)_PASSWORD=$') {
            $_ + [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
        } else { $_ }
    } | Set-Content .env -Encoding ascii
}
```

Skrip melewati berkas `.env` yang sudah ada. Jika `OWAFS_DB_PASSWORD` kosong atau belum ada, isi hanya variabel tersebut dengan kata sandi acak dari pengelola kata sandi untuk volume baru. Untuk volume lama gunakan kata sandi saat inisialisasi atau hasil rotasi terakhir.

Jika memakai `.env` Tahap 1B, tambahkan `OWAFS_APP_PASSWORD` dengan kata sandi acak yang berbeda dari `OWAFS_DB_PASSWORD`. Gunakan 64 karakter heksadesimal seperti contoh generator di atas. Layanan `provision` menetapkan kata sandi awal `owafs_app` hanya jika belum ada dan memeriksa login pada setiap eksekusi. Akun ini dapat membaca kolom autentikasi dan mengelola tenant sesuai lingkup transaksi. Hanya administrator yang mendaftarkan aplikasi.

## Menjalankan gateway dengan Compose

Jalankan dari akar proyek. Layanan `migrate` dan `provision` selesai dengan kode 0. PostgreSQL dan gateway tetap berjalan.

```powershell
docker compose config --quiet
docker compose up -d --build --wait gateway
docker compose ps
curl.exe -i http://127.0.0.1:8080/healthz
curl.exe -i http://127.0.0.1:8080/readyz
docker compose logs --tail 10 gateway
```

Database `owafs` tersedia di `127.0.0.1:15432`. Ubah `OWAFS_DB_PORT` di `.env` jika port terpakai. Akun `owafs_admin` khusus administrasi dan migrasi lokal. PostgreSQL memakai kata sandi dari `.env` saat volume pertama kali dibuat. Mengubah berkas ini saja tidak mengganti kata sandi database yang sudah ada. Jangan bagikan `.env` atau keluaran Compose yang memuat nilai rahasia.

| GET | Saat normal | Saat PostgreSQL terputus |
|---|---|---|
| `/healthz` | 200 / `ok` | 200 / `ok` |
| `/readyz` | 200 / `ready` | 503 / `unavailable` |

Kedua endpoint mengembalikan JSON dengan kolom `status`. Kesiapan memerlukan koneksi PostgreSQL dan izin skema serta akses tabel aplikasi dan tenant dalam dua detik. Cocokkan `X-Request-ID` pada respons dengan `request_id` di log. Log mencatat pola rute, status HTTP dan durasi dalam milidetik tanpa URL mentah, header, isi permintaan atau detail kesalahan database.

### Verifikasi migrasi dan persistensi (M1.1)

Pada volume baru, migrasi V1 membuat skema `gateway`. Jalankan ulang migrasi dan periksa riwayat sebelum dan sesudah pembuatan ulang container:

```powershell
docker compose run --rm migrate
docker compose exec postgres psql -U owafs_admin -d owafs -c "SELECT version, success, to_regnamespace('gateway') FROM public.flyway_schema_history;"
docker compose up -d --force-recreate --wait postgres
docker compose exec postgres psql -U owafs_admin -d owafs -c "SELECT version, success, to_regnamespace('gateway') FROM public.flyway_schema_history;"
docker compose run --rm migrate validate
```

Hasil Tahap 1D harus tetap dua baris sukses, versi 1 dan 2. V2 membuat tabel aplikasi dan tenant beserta kebijakan isolasi baris. Tambahkan perubahan berikutnya sebagai berkas baru, misalnya `V3__nama_perubahan.sql`. Pertahankan isi migrasi yang pernah diterapkan agar checksum tetap cocok.

Gunakan `docker compose down` untuk menghentikan layanan sambil mempertahankan volume `postgres_data`. Opsi `-v` menghapus data lokal.

## Alternatif menjalankan Go langsung dari PowerShell

Gunakan Go 1.27 atau lebih baru dari [unduhan Go](https://go.dev/dl/). Jika Go sudah ada di PATH, lewati langkah berikut. Untuk instalasi portabel, ekstrak arsip Go Windows ke `.tools` di akar proyek dan jalankan per sesi PowerShell:

```powershell
$env:Path = "$(Resolve-Path .tools/go/bin);$env:Path"
```

Dari akar proyek, hentikan gateway Compose jika memakai port yang sama. Siapkan database dan akun lewat Compose. Gunakan Ctrl+C untuk menghentikan server Go.

```powershell
go version
docker compose stop gateway
docker compose run --rm -T provision
go run ./cmd/gateway
```

Port bawaan 8080 mengikuti koleksi Postman. Untuk mencoba port lain, atur variabel lingkungan proses:

```powershell
$env:OWAFS_PORT = '9090'
go run ./cmd/gateway
Remove-Item Env:OWAFS_PORT
```

Nilai port kosong menggunakan port bawaan. Nilai selain angka desimal 1–65535 membuat program keluar dengan kode gagal. Go membaca `.env` dari direktori kerja dan mengutamakan variabel proses. Lihat [contoh konfigurasi](.env.example). Go memakai `127.0.0.1` sebagai host HTTP dan PostgreSQL lokal. Compose mengatur `OWAFS_BIND_HOST` dan `OWAFS_DB_HOST` di jaringan container serta hanya membuka port host di loopback. Koneksi PostgreSQL tanpa TLS ini khusus lingkungan lokal.

## Mendaftarkan aplikasi lokal dan sinkronisasi toko

Jalankan dari akar proyek setelah Compose sehat. Pilih nama aplikasi unik dengan 1–64 huruf ASCII, angka, tanda hubung atau garis bawah. Contoh berikut mendaftarkan satu aplikasi lokal. Jalankan baris pendaftaran sekali saja. Simpan hasilnya di pengelola rahasia backend. Database hanya menyimpan hash SHA-256 dan tidak dapat menampilkan ulang kunci.

```powershell
$appKey = & ./deployments/new-application.ps1 -Name contoh-lokal
$headers = @{ 'X-API-Key' = $appKey }
$base = 'http://127.0.0.1:8080/v1/tenants'
$tenant = Invoke-RestMethod "$base/by-external-id/128" -Method Put -Headers $headers -ContentType 'application/json' -Body '{"name":"Toko Uji"}'
Invoke-RestMethod "$base/$($tenant.tenant_id)" -Headers $headers
```

Kunci hanya untuk backend. Jangan memasukkannya ke browser, log, atau koleksi Postman yang disimpan di Git. Untuk menonaktifkan aplikasi contoh, jalankan perintah berikut. Permintaan selanjutnya akan mendapat 401.

```powershell
docker compose exec postgres psql -U owafs_admin -d owafs -c "UPDATE gateway.applications SET enabled=false WHERE name='contoh-lokal';"
```

Kueri di `db/queries` memfilter aplikasi. PostgreSQL juga membatasi baris tenant berdasarkan aplikasi yang ditetapkan dalam transaksi. Setelah mengubah skema atau kueri, buat ulang kode `internal/storage` dari PowerShell:

```powershell
docker run --rm -v "${PWD}:/src" -w /src sqlc/sqlc:1.30.0 generate
```

## Verifikasi fondasi

Jalankan dari akar proyek dengan PowerShell 7.2+, Go 1.27 dan Docker Compose yang mendukung `--wait`. Di Windows, skrip otomatis memakai Go di `.tools/go/bin` jika tersedia. Tidak diperlukan `.env` atau kredensial APDERIS.

```powershell
./tests/foundation.ps1
```

Skrip memeriksa modul, format, build, `go vet` dan tes Go sebelum menjalankan [uji integrasi](tests/tenants.ps1). Jalankan `./tests/tenants.ps1` untuk mengulang hanya bagian integrasi. Kedua perintah berhenti jika ada pemeriksaan yang gagal.

Uji integrasi memakai proyek Compose unik, port loopback dinamis, dua aplikasi sintetis dan volume baru. Penghentian serta pembuatan ulang PostgreSQL hanya dilakukan dalam proyek uji. Skrip membersihkan sumber daya proyek tersebut di akhir. Hasil lengkap ditandai `PASS foundation`. Lihat [skenario pengujian](docs/pengujian.md) untuk cakupan.

[GitHub Actions](.github/workflows/foundation.yml) menjalankan pemeriksaan yang sama untuk push dan pull request serta memeriksa apakah hasil sqlc sesuai dengan kode yang disimpan di Git. Alur ini tidak melakukan deployment.

## Struktur

- [compose.yaml](compose.yaml) mengatur layanan lokal.
- [db/migrations](db/migrations) menyimpan migrasi SQL berversi.
- `cmd/gateway` memuat titik masuk program.
- `internal/config` membaca dan memvalidasi konfigurasi.
- `internal/httpapi` menangani rute dan log HTTP.
- [Dokumentasi teknis](docs/README.md) memuat keputusan, kontrak dan [milestone](docs/blueprint.md).

## Pengamanan produksi

- Isi `OWAFS_CALLBACK_HOSTS` dengan pasangan host dan port HTTPS yang disetujui operator, dipisahkan koma, misalnya `hooks.example.com:443`. Daftar kosong menolak seluruh callback aplikasi. Untuk tujuan internal yang benar-benar diperlukan, gunakan `OWAFS_CALLBACK_INTERNAL_HOSTS` secara terpisah, misalnya `permissions.internal:8443`. Daftar ini juga mengizinkan HTTP sehingga aksesnya harus dilindungi jaringan. Perubahan memerlukan restart gateway. Callback yang tersimpan diperiksa kembali saat dikirim.
- Gateway memeriksa seluruh hasil DNS saat koneksi dibuat, menghubungkan langsung ke IP yang telah diperiksa, dan menolak pengalihan serta proxy HTTP. Batasi egress gateway pada firewall. Uji DNS, IPv6, metadata, dan tujuan internal di jaringan tujuan.
- Atur `OWAFS_ENV=production`, `OWAFS_DB_SSLMODE=verify-full`, serta `OWAFS_DB_ROOT_CERT` ke lokasi sertifikat CA yang tersedia di dalam container. Nama host database harus cocok dengan sertifikat. Batasi akses database melalui firewall. Compose bawaan menggunakan konfigurasi lokal dan memerlukan konfigurasi TLS PostgreSQL serta pemasangan CA untuk produksi.
- Simpan `OWAFS_MEDIA_KEY` independen berupa 32 byte dalam Base64 melalui pengelola rahasia. Media unduhan diproses dalam memori dengan batas ukuran dan jumlah unduhan. Cache tetap terenkripsi. Cadangkan kunci bersama data terenkripsi. Sebelum rotasi, siapkan migrasi enkripsi atau pemulihan dengan kunci lama untuk descriptor dan cache yang sudah ada. Mengganti kunci langsung membuat data lama tidak dapat dibaca.
- Terapkan pembatasan laju dan koneksi per IP pada reverse proxy, termasuk jalur `/v1/realtime`. Gateway membatasi koneksi WebSocket total dan koneksi yang menunggu autentikasi serta memeriksa Origin sebelum upgrade. Tiket tetap sekali pakai. Atur TLS publik, enkripsi disk dan cadangan sesuai lingkungan.
- Log `database_pool` mencatat jumlah koneksi terpakai dan waktu tunggu kumulatif. Pantau kenaikan waktu tunggu serta pembatalan akuisisi. CI menjalankan govulncheck dan pemindaian image Trivy untuk temuan HIGH dan CRITICAL yang memiliki perbaikan. Dependabot memeriksa pembaruan mingguan.
