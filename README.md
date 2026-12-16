# OWAFS WhatsApp Gateway

Tahap 1B menyediakan PostgreSQL dan migrasi lokal melalui Docker Compose. Program Go masih memeriksa konfigurasi port lalu berhenti. Server HTTP dan pemeriksaan kesiapan database dari gateway menyusul pada Tahap 1C.

## Database lokal

Jalankan Docker Desktop dengan container Linux dan Compose v2 atau lebih baru. Jalankan semua perintah dari akar proyek. Jika `.env` sudah tersedia dan berisi kata sandi, langsung jalankan Compose. Untuk instalasi baru, buat `.env` dengan PowerShell 7.2+:

```powershell
if (!(Test-Path .env)) {
    $password = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    (Get-Content .env.example) -replace '^OWAFS_DB_PASSWORD=$', "OWAFS_DB_PASSWORD=$password" | Set-Content .env -Encoding ascii
    Remove-Variable password
}
```

Skrip melewati berkas `.env` yang sudah ada. Jika `OWAFS_DB_PASSWORD` kosong atau belum ada, isi hanya variabel tersebut dengan kata sandi acak dari pengelola kata sandi untuk volume baru. Untuk volume lama gunakan kata sandi saat inisialisasi atau hasil rotasi terakhir.

Mulai PostgreSQL dan jalankan migrasi. Perintah kedua menunggu PostgreSQL sehat. Setelah berhasil, Flyway berhenti dengan kode 0.

```powershell
docker compose config --quiet
docker compose run --rm migrate
docker compose ps
docker compose run --rm migrate info
```

Database `owafs` tersedia di `127.0.0.1:15432`. Ubah `OWAFS_DB_PORT` di `.env` jika port terpakai. Akun `owafs_admin` khusus administrasi dan migrasi lokal. PostgreSQL memakai kata sandi dari `.env` saat volume pertama kali dibuat. Mengubah berkas ini saja tidak mengganti kata sandi database yang sudah ada. Jangan bagikan `.env` atau keluaran Compose yang memuat nilai rahasia.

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

## Menjalankan dari PowerShell

Gunakan Go 1.27 atau lebih baru dari [unduhan Go](https://go.dev/dl/). Jika Go sudah ada di PATH, lewati langkah berikut. Untuk instalasi portabel, ekstrak arsip Go Windows ke `.tools` di akar proyek dan jalankan per sesi PowerShell:

```powershell
$env:Path = "$(Resolve-Path .tools/go/bin);$env:Path"
```

Dari akar proyek, periksa versi dan jalankan program:

```powershell
go version
go run ./cmd/gateway
```

Port bawaan 8080 mengikuti koleksi Postman. Untuk mencoba port lain, atur variabel lingkungan proses:

```powershell
$env:OWAFS_PORT = '9090'
go run ./cmd/gateway
Remove-Item Env:OWAFS_PORT
```

Nilai kosong menggunakan port bawaan. Nilai selain angka desimal 1–65535 membuat program keluar dengan kode gagal. [Contoh konfigurasi](.env.example) mendokumentasikan variabel yang tersedia. Program tidak membaca berkas `.env` secara otomatis.

## Verifikasi

```powershell
go build -o ./bin/gateway.exe ./cmd/gateway
go vet ./...
go test ./...
```

## Struktur

- [compose.yaml](compose.yaml) mengatur PostgreSQL dan Flyway.
- [db/migrations](db/migrations) menyimpan migrasi SQL berversi.
- `cmd/gateway` memuat titik masuk program.
- `internal/config` membaca dan memvalidasi konfigurasi.
- [Dokumentasi teknis](docs/README.md) memuat keputusan, kontrak dan [milestone](docs/blueprint.md).
