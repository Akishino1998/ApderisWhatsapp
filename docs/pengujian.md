# Rencana verifikasi per milestone

[Indeks](README.md) · [Kebijakan](kebijakan.md) · [Operasional](operasional.md)

M1.1 dapat dijalankan mengikuti [panduan lokal](../README.md). Untuk menguji gangguan pada lingkungan lokal yang sedang tidak digunakan, hentikan PostgreSQL dengan `docker compose stop postgres`. Periksa bahwa `/healthz` tetap 200 dan `/readyz` menjadi 503. Pulihkan dengan `docker compose up -d --wait postgres` lalu pastikan `/readyz` kembali 200 tanpa memulai ulang gateway.

[Uji integrasi tenant](../tests/tenants.ps1) mencakup M1.2 dan bagian tenant dari M1.3. Uji pertukaran UUID akun menunggu Tahap 2.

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
