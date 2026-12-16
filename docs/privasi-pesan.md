# Privasi dan status baca

Gateway menyimpan penanda untuk pesan sekali lihat, sementara, dan spoiler.
Isinya tidak disimpan atau dimasukkan ke pencarian. Media biasa dapat diunduh
saat pengguna memilih tombol unduh. Descriptor terenkripsi disimpan di basis
data. Berkas sementara dihapus setelah respons selesai. Batas tiap unduhan
32 MiB dan paling banyak empat unduhan berjalan bersamaan. Media yang sumbernya
kedaluwarsa atau tidak dapat diakses ditandai tidak tersedia. Pesan yang dicabut
menjadi penanda permanen untuk mencegah pemulihan isi melalui pengiriman ulang.
Perubahan teks menghapus teks lama dari baris pesan dan hasil pencarian.

Status baca internal dicatat per pengguna melalui permintaan eksplisit atas
pesan yang terlihat. Browser mengirim permintaan ketika halaman aktif dan pesan
masuk terlihat di layar. Gateway mengantrekan tanda dibaca WhatsApp untuk
pesan masuk yang memenuhi syarat dan memeriksa izin kembali sebelum mengirim.
Pesan sementara dan sekali lihat tidak menghasilkan tanda dibaca WhatsApp.
Status baca dari perangkat lain dapat berubah melalui WhatsApp.

Jika entitlement menetapkan `message_days` atau `media_days`, pemindai
retensi menghapus isi pesan atau descriptor yang melewati batas. Metadata
pesan yang kedaluwarsa tetap tersimpan sebagai penanda. Batas `media_bytes`
belum digunakan untuk cache permanen karena berkas media belum disimpan
permanen.
