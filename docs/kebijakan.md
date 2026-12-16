# Aturan yang berlaku dan kondisi batas

[Indeks](README.md) · [Integrasi](integrasi.md) · [Pengujian](pengujian.md)

## Keputusan Q73–Q75

Data layanan pelanggan disimpan di APDERIS sesuai [ADR 0006](adr/0006-layanan-pelanggan-apderis.md). Rincian tabel, nama izin, serta contoh perhitungan di dokumen teknis masih berupa usulan. Q75 mencakup dokumentasi dan peninjauan sebelum [Tahap 1A](../README.md).

| Keputusan Q74 | Default yang disetujui | Contoh |
|---|---|---|
| JWT | 5 menit | Token terbit 09.00 WITA berakhir 09.05 WITA |
| Tanda dibaca WhatsApp | Saat pengguna melihat pesan | Pemuatan latar belakang tidak mengirim tanda dibaca |
| Chat manual | 15 menit | Pesan untuk 09.00 berhenti menunggu pukul 09.15 |
| Notifikasi transaksi | 24 jam | Acuan waktu pengiriman yang dijadwalkan |
| Invoice | 24 jam | Usulan tambahan agar invoice yang dibatalkan tidak dikirim |
| Downgrade tanpa pilihan | Pertahankan akun utama | Berlaku setelah masa tenggang tiga hari |
| Akun diarsipkan | Batalkan pesan terjadwal | Pesan tidak dipindah ke nomor lain |

Nilai relevan dapat diubah melalui konfigurasi. Simpan versi kebijakan yang dipakai agar perubahan dapat diaudit. Masa simpan media, riwayat, dan jumlah byte paket belum ditetapkan.

## Usulan otorisasi efektif

Periksa akses toko aktif, batas paket dan hak global lebih dulu. Untuk karyawan, gunakan pengecualian individu jika ada, lalu izin role yang diberikan owner. Tanpa pemberian akses, tolak. Pengecualian tidak dapat melampaui batas global atau membuka toko lain. Owner tetap terikat lingkup toko. Hitung ulang ketika berpindah toko atau paket berubah.

| Operasi | Syarat dalam lingkup akun |
|---|---|
| Daftar chat, riwayat, media, pencarian, event | `whatsapp.view` |
| Grup termasuk judul, cuplikan dan jumlah belum dibaca | Tambahkan `whatsapp.group` untuk seluruh grup akun |
| Mengirim dan menjadwalkan | Tambahkan `whatsapp.send`, akun aktif, dan izin grup bila relevan |
| Arsip nomor | Tambahkan `whatsapp.archive`, akses hanya-baca |
| Pairing atau putus sesi | Owner atau `whatsapp.manage`. Periksa ulang saat mengirim kode |
| Mengatur paket dan pencabutan | Backend APDERIS dengan kredensial aplikasi dan pemeriksaan kewenangan peminta |
| Statistik lintas aplikasi | Pengelola gateway melalui panel terpisah tanpa isi percakapan |

Terapkan pemeriksaan yang sama pada catatan internal dan daftar penugasan APDERIS. Izin grup mencakup grup baru secara otomatis. Jelaskan efek ini kepada owner saat mengaktifkan izin.

## Usulan pencabutan dan pemulihan

1. APDERIS menyimpan perubahan izin dan tugas pencabutan dalam satu transaksi. Versi bertambah per pengguna dan lingkup. Hentikan penerbitan token lama.
2. Gateway menyimpan versi tertinggi, menolak tiket dan JWT lama, menutup koneksi terkait, serta menghentikan aliran media bila memungkinkan. Pemrosesan versi yang sama aman diulang.
3. Saat kedua VPS terputus, permintaan lama mungkin masih berlaku sampai token berakhir. Batasi masa tiket dan koneksi dengan waktu kedaluwarsa JWT asal. Jangan memperpanjang sesi dari gateway saja.
4. Browser menutup tampilan toko lama, membuang data lokal, lalu meminta izin baru. Berkas yang sudah diunduh ke perangkat tidak dapat ditarik kembali.
5. Untuk pesan manual terjadwal, periksa kembali hak pengirim saat jatuh tempo. Jika verifikasi tidak tersedia, tunda sampai batas berlaku. Jika hak telah dicabut, batalkan dengan alasan tercatat.

## Transisi akun

Migrasi V3 menyimpan status kepemilikan dan koneksi secara terpisah. Tenant baru dan lama mendapat entitlement versi 0 dengan satu slot. Versi berikutnya tersimpan sebagai riwayat. Penurunan kuota mencatat tenggat 72 jam. Reservasi dan penegakan kuota menyusul pada Tahap 2B.

Pisahkan status kepemilikan dari status koneksi. Akun aktif yang kehilangan koneksi tetap memakai kuota. Reservasi pairing memiliki batas waktu. Lepas slot jika kedaluwarsa. Pasangan yang sudah terikat dapat tersambung ulang tanpa mengambil slot baru.

Saat kuota turun, simpan tenggat dan daftar pilihan owner. Di akhir tenggat, kunci baris kebijakan tenant, baca versi terakhir, dan batalkan tindakan jika paket sudah dipulihkan. Pertahankan pilihan sah atau akun utama. Untuk slot tersisa, usulkan urutan akun aktif terlama lalu UUID. Jika akun utama belum tercatat, minta owner menetapkannya sebelum aktivasi akun kedua.

Ubah akun selebihnya menjadi arsip, batalkan jadwal dan pekerjaan yang belum dikirim, serta buat event dalam transaksi yang sama. Pekerja memeriksa status akun kembali sebelum mengirim. Jika sudah ada upaya dengan hasil tidak pasti, pertahankan status `unknown` untuk rekonsiliasi. Tolak pengiriman baru dan putus sesi. Arsip hanya dapat dibaca sesuai retensi dan izin.
