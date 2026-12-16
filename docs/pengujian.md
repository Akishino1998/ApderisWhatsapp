# Rencana verifikasi per milestone

[Indeks](README.md) · [Kebijakan](kebijakan.md) · [Operasional](operasional.md)

Jalankan [verifikasi fondasi](../tests/foundation.ps1) sesuai [panduan lokal](../README.md#verifikasi-tahap-1). [Uji integrasi](../tests/tenants.ps1) membuat lingkungan sementara dengan PostgreSQL dan gateway sungguhan.

- M1.1 membandingkan versi, checksum dan waktu migrasi setelah migrasi ulang serta penggantian container database. Saat PostgreSQL berhenti, `/healthz` tetap 200, sedangkan `/readyz` dan pembacaan tenant menghasilkan 503. Setelah pemulihan, cek waktu mulai gateway, jumlah tenant dan nama toko yang diperbarui.
- M1.2 mencakup permintaan identik, perubahan nama, dua aplikasi dengan ID eksternal sama, ID dengan nol di depan serta enam permintaan serentak untuk A/130.
- M1.3 mencakup pertukaran UUID tenant dua arah, pembatasan baris PostgreSQL dengan dan tanpa lingkup aplikasi, kredensial nonaktif dan pemeriksaan log. Pertukaran UUID akun menunggu Tahap 2. Pemeriksaan event, pencarian dan media mengikuti implementasi masing-masing.

Untuk skenario berikutnya gunakan data sintetis dan nomor khusus staging. Siapkan aplikasi A dan B dengan ID toko eksternal 128 di keduanya, toko A/129, dua karyawan A/128, satu owner, satu akun aktif, satu grup, serta satu akun arsip. Ulangi skenario negatif melalui REST, WebSocket, pencarian dan unduhan bila relevan.

| ID | Tindakan | Bukti lulus |
|---|---|---|
| M1.1 | Jalankan migrasi dari database kosong lalu ulangi migrasi | Versi skema sama, tidak ada data ganda. Layanan siap setelah database tersedia |
| M1.2 | Simpan A/128 dua kali, B/128 sekali | Dua UUID berbeda. Pembaruan A mempertahankan ID pertama |
| M1.3 | Tukar UUID akun atau tenant dengan milik aplikasi lain | 404, tanpa bocoran judul, nomor, hitungan dan event |
| M2.1 | Dua permintaan serentak mengambil slot akun terakhir | Tepat satu reservasi berhasil, lainnya menerima konflik |
| M2.2 | Pasangkan nomor yang masih terikat ke toko lain meski offline | Tolak tanpa mengungkap identitas toko lain. Bersihkan reservasi gagal |
| M2.3 | Restart proses dengan sesi valid lalu uji logout dari HP | Sesi valid tersambung tanpa QR. Logout meminta pairing baru dan memberi tahu owner |
| M3.1 | Dua karyawan membuka chat, satu membalas | Keduanya melihat satu balasan. Pengirim internal tepat. Centang terkirim menunggu konfirmasi |
| M3.2 | Cabut akses saat WebSocket aktif lalu ulangi dengan jalur pencabutan putus | Saat tersambung, koneksi berhenti setelah pencabutan diterima. Saat terputus, sesi berakhir paling lambat pada kedaluwarsa JWT asal |
| M3.3 | Muat pesan di latar belakang, lalu tampilkan pada satu browser | Default hanya mengirim tanda dibaca saat terlihat. Posisi baca karyawan kedua tidak berubah |
| M3.4 | Ubah izin grup lalu masuk grup baru | Pengguna dengan izin melihat seluruh grup. Pengguna tanpa izin tidak menerima judul, media, pencarian atau event grup |
| M4.1 | Hilangkan respons 202 dan ulangi kunci yang sama | ID pesan tetap. Perubahan payload dengan kunci sama menghasilkan 409 |
| M4.2 | Matikan pekerja setelah pengiriman sebelum konfirmasi | Status unknown, tanpa kirim ulang otomatis. Status pulih saat bukti diterima |
| M4.3 | Uji chat setelah 14 menit 59 detik lalu tepat 15 menit dari jadwal. Ulangi di sekitar batas 24 jam untuk transaksi dan invoice | Sebelum batas masih memenuhi syarat. Tepat pada batas, pekerjaan yang masih mengantre berubah menjadi expired. Percobaan ulang tidak memperpanjang waktu |
| M4.4 | Kirim webhook identik dua kali, lalu ubah byte payload tanpa tanda tangan baru | Satu pencatatan bisnis. Payload yang berubah ditolak |
| M5.1 | Buka media baru ketika kuota penuh lalu batalkan unduhan | Tidak ada salinan permanen. Penghitung kuota tetap. Teks masuk tetap diproses |
| M5.2 | Edit lalu hapus pesan, periksa pencarian, cache, dan audit | Teks lama tidak muncul. Metadata perubahan tetap tersedia |
| M5.3 | Coba akses ulang media sekali lihat dan pesan kedaluwarsa | Akses ulang ditolak. Jika dukungan belum memadai, tampilkan penanda saja |
| M5.4 | Turunkan paket tiga akun ke satu, tanpa pilihan selama tiga hari | Akun utama bertahan. Dua arsip hanya-baca. Seluruh jadwal terkait dibatalkan |
| M5.5 | Pulihkan paket tepat sebelum tenggat | Pekerjaan downgrade lama tidak mengarsipkan akun |
| M6.1 | Buat dua pelanggan bernomor sama lalu pilih secara manual | Relasi mengarah ke pilihan pengguna di toko aktif saja |
| M6.2 | Ulangi contoh 09.00–09.04 pada [integrasi](integrasi.md) dengan urutan webhook terbalik | Satu siklus dan waktu respons 240 detik. Tidak ada isi catatan internal di gateway |
| M6.3 | Cabut persetujuan setelah kampanye dijadwalkan | Penerima dikecualikan sebelum pengiriman. Alasan tercatat |
| M7.1 | Uji panel dari IP di luar daftar dan akun tanpa MFA | Akses ditolak. Panel yang sah tidak memperlihatkan isi pesan |
| M7.2 | Pulihkan cadangan di lingkungan terisolasi | Kehilangan data maksimal satu jam dan pemulihan maksimal dua jam. Catat sesi yang perlu pairing |
| M7.3 | Uji 10, 25, 50 sesi beserta restart dan backup | Catat jumlah nyata dan simulasi, penggunaan sumber daya, latensi dan waktu pemulihan antrean. Jangan klaim kapasitas di atas hasil pengujian |

Untuk setiap percobaan catat versi build, lingkungan, kondisi awal, waktu UTC, ID permintaan sintetis, hasil aktual dan status lulus atau gagal. Jangan lampirkan kredensial atau percakapan pelanggan. Kegagalan isolasi, pengiriman ganda, atau kehilangan data harus ditelusuri sebelum rilis.

## Hasil verifikasi lokal Tahap 1E

Kode gateway `c6a967e`, Windows amd64, Go 1.27.5, Docker Compose 5.5.1, PostgreSQL 17.12 dan Flyway 11.20.3. Pengujian berjalan pada 16 Desember 2026 pukul 18:51:02–18:51:40 UTC di proyek Compose baru dengan volume kosong. Build, pemeriksaan modul, format, `go vet` dan lima tes Go lulus.

| Skenario | Hasil aktual | Contoh ID permintaan sintetis |
|---|---|---|
| M1.1 lulus | V1 dan V2 tetap sama. Lima tenant bertahan. GET tenant berubah dari 503 menjadi 200 setelah database dibuat ulang. Proses gateway tetap sama. | `IQZD7D3KUL7ZJATWHUHTIRBKWF` dan `V75JS5JE5ZXEXB6S33HOUU3H2X` |
| M1.2 lulus | A/128 mempertahankan UUID setelah pembaruan. B/128 mendapat UUID berbeda. Enam PUT serentak untuk A/130 menghasilkan satu UUID. | `SQIHPOUVYECEAW42TPFCDI57DH` |
| M1.3 tenant lulus | Akses silang dua arah menghasilkan 404. Peran gateway tanpa lingkup melihat nol baris. Lingkup B hanya melihat toko B. | `JO76IA5S364FAOB4MBGDJHO23G` dan `VTAKRKMDZWTX3O6WI4FJPH3FXT` |

Hasil ini hanya mencakup lingkungan lokal. Pengujian akun WhatsApp dan eksekusi di GitHub Actions belum dilakukan.

## Verifikasi skema Tahap 2A

[Uji integrasi](../tests/tenants.ps1) memeriksa kuota awal satu akun, pembaruan versi, pengulangan identik, konflik versi, tenggat penurunan dan isolasi entitlement. [Uji SQL](../tests/account-schema.sql) memeriksa keunikan nomor aktif, akun utama, hubungan tenant, reservasi dan status arsip. Pengujian SQL berjalan dalam transaksi yang dibatalkan.

## Verifikasi reservasi Tahap 2B

Skrip integrasi mengirim delapan permintaan serentak untuk satu slot dan mengharapkan satu respons 201 serta tujuh respons 409. [Tes siklus reservasi](../internal/account/reservation_integration_test.go) memeriksa pengulangan, konflik peminta, aktivasi nomor sintetis, nomor ganda dan pelepasan slot kedaluwarsa. Tes ini memakai database sementara yang disiapkan skrip integrasi. Pairing WhatsApp sungguhan menyusul.

## Verifikasi sesi Tahap 2C

[Tes penyimpanan sesi](../internal/whatsapp/store_integration_test.go) menyimpan perangkat sintetis, menghubungkannya ke akun, menutup lalu membuka kembali penyimpanan, dan memeriksa kunci perangkat serta penolakan akses lintas aplikasi. Jalankan melalui `./tests/foundation.ps1` untuk menyiapkan database terisolasi. Tes ini tidak membuka koneksi WhatsApp.

## Verifikasi pairing Tahap 2D

[Tes pairing](../internal/whatsapp/pairing_test.go) memeriksa status, pengulangan, batas satu pairing per akun, isolasi peminta, dan kedaluwarsa dengan adapter sintetis. Uji integrasi HTTP memeriksa penolakan nomor tidak valid, peminta berbeda, dan ID pairing yang tidak dikenal. Pengujian QR dan kode pada WhatsApp nyata memerlukan nomor staging khusus.
