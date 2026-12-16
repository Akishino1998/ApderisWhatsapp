# Satu tenant untuk setiap toko

Setiap toko APDERIS memiliki kuota dan izin sendiri meski beberapa toko dimiliki orang yang sama. Gateway memberi setiap tenant UUID dan menyimpan `id_toko` sebagai `external_id` yang unik dalam lingkup aplikasi. Aplikasi lain dapat menggunakan ID eksternal yang sama tanpa berbagi data atau akun WhatsApp.
