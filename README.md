# OWAFS WhatsApp Gateway

Tahap 1A menyediakan modul Go dan pemeriksaan konfigurasi lokal. Program menampilkan port yang akan digunakan lalu berhenti. PostgreSQL dan server HTTP menyusul pada Tahap 1B dan 1C.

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

- `cmd/gateway` memuat titik masuk program.
- `internal/config` membaca dan memvalidasi konfigurasi.
- [Dokumentasi teknis](docs/README.md) memuat keputusan, kontrak dan [milestone](docs/blueprint.md).
