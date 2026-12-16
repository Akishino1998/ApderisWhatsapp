# Browser mengakses gateway secara langsung

APDERIS mengautentikasi pengguna dan menerbitkan token sementara dengan batas aplikasi, toko, akun WhatsApp, pengguna, dan izin. Browser menggunakan REST dan WebSocket langsung ke gateway agar lalu lintas chat dan media tidak membebani VPS APDERIS. Gateway harus memeriksa hak akses pada setiap operasi dan menangani perubahan izin selama koneksi berlangsung.
