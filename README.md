# OWAFS WhatsApp Gateway

Tahap 1C menyediakan server HTTP Go dengan Chi, log JSON dan pemeriksaan kesehatan. Docker Compose menjalankan PostgreSQL, migrasi Flyway, penyiapan akun database, lalu gateway. API bisnis dan koneksi WhatsApp belum tersedia.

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

Jika memakai `.env` Tahap 1B, tambahkan `OWAFS_APP_PASSWORD` dengan kata sandi acak yang berbeda dari `OWAFS_DB_PASSWORD`. Gunakan 64 karakter heksadesimal seperti contoh generator di atas. Layanan `provision` menetapkan kata sandi awal `owafs_app` hanya jika belum ada dan memeriksa login pada setiap eksekusi. Akun ini hanya mendapat hak penggunaan skema `gateway` pada tahap ini.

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

Kedua endpoint mengembalikan JSON dengan kolom `status`. Kesiapan memerlukan koneksi PostgreSQL dan izin penggunaan skema `gateway` dalam dua detik. Cocokkan `X-Request-ID` pada respons dengan `request_id` di log. Log mencatat pola rute, status HTTP dan durasi dalam milidetik tanpa URL mentah, header, isi permintaan atau detail kesalahan database.

### Verifikasi migrasi dan persistensi (M1.1)

Pada volume baru, migrasi V1 membuat skema `gateway`. Jalankan ulang migrasi dan periksa riwayat sebelum dan sesudah pembuatan ulang container:

```powershell
docker compose run --rm migrate
docker compose exec postgres psql -U owafs_admin -d owafs -c "SELECT version, success, to_regnamespace('gateway') FROM public.flyway_schema_history;"
docker compose up -d --force-recreate --wait postgres
docker compose exec postgres psql -U owafs_admin -d owafs -c "SELECT version, success, to_regnamespace('gateway') FROM public.flyway_schema_history;"
docker compose run --rm migrate validate
```

Hasil Tahap 1B harus tetap satu baris dengan versi 1, sukses dan skema `gateway`. Tambahkan perubahan berikutnya sebagai berkas baru, misalnya `V2__nama_perubahan.sql`. Pertahankan isi migrasi yang pernah diterapkan agar checksum tetap cocok.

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

## Verifikasi

```powershell
go build -o ./bin/gateway.exe ./cmd/gateway
go vet ./...
go test ./...
```

## Struktur

- [compose.yaml](compose.yaml) mengatur layanan lokal.
- [db/migrations](db/migrations) menyimpan migrasi SQL berversi.
- `cmd/gateway` memuat titik masuk program.
- `internal/config` membaca dan memvalidasi konfigurasi.
- `internal/httpapi` menangani rute dan log HTTP.
- [Dokumentasi teknis](docs/README.md) memuat keputusan, kontrak dan [milestone](docs/blueprint.md).
