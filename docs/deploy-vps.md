# Deploy OWAFS ke VPS

Panduan ini memakai Ubuntu 24.04 LTS, Docker Compose, Caddy dan PostgreSQL 17. Mulai dengan 2 vCPU / 4 GB RAM untuk staging. Ukur beban sesi dan kapasitas disk sebelum menentukan ukuran produksi.

## 1. Siapkan VPS dan DNS

1. Siapkan VPS SSD, akses SSH dan pengguna dengan sudo.
2. Arahkan record DNS A whatsapp.apderis.com ke IP publik VPS. Tambahkan AAAA hanya jika IPv6 berfungsi.
3. Izinkan TCP 80 dan 443 di firewall provider. Batasi SSH ke IP operator jika memungkinkan. UDP 443 opsional untuk HTTP/3.
4. Jangan buka port 5432, 15432 atau 8080 ke internet.

Contoh UFW untuk VPS baru. Sesuaikan port SSH sebelum mengaktifkan firewall agar akses tidak terputus.

~~~bash
sudo apt update
sudo apt install -y ufw git curl openssl ca-certificates age
sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw enable
~~~

## 2. Instal Docker

Ikuti [repositori resmi Docker Ubuntu](https://docs.docker.com/engine/install/ubuntu/).

~~~bash
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc
sudo tee /etc/apt/sources.list.d/docker.sources > /dev/null <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $(. /etc/os-release && echo "$VERSION_CODENAME")
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF
sudo apt update
sudo apt install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
sudo systemctl enable --now docker
sudo docker compose version
~~~

Go, Flyway, Caddy dan PostgreSQL dijalankan melalui image Docker.

## 3. Ambil kode dan buat konfigurasi

Ganti URL dengan repository yang memiliki akses. Jalankan perintah selanjutnya dari akar proyek.

~~~bash
git clone URL_REPOSITORY owafs
cd owafs
umask 077
cat > .env <<EOF
OWAFS_PORT=8080
OWAFS_DB_PORT=15432
OWAFS_DB_PASSWORD=$(openssl rand -hex 32)
OWAFS_APP_PASSWORD=$(openssl rand -hex 32)
OWAFS_MEDIA_KEY=$(openssl rand -base64 32)
OWAFS_DOMAIN=whatsapp.apderis.com
OWAFS_ADMIN_EDGE_CIDRS=127.0.0.1/32
OWAFS_ADMIN_USER=
OWAFS_ADMIN_PASSWORD_HASH=
OWAFS_ADMIN_TOTP_SECRET=
OWAFS_ADMIN_ALLOWED_IPS=
OWAFS_ADMIN_TRUSTED_PROXIES=
OWAFS_ALERT_ENDPOINT=
OWAFS_ENV=local
OWAFS_DB_SSLMODE=disable
OWAFS_CALLBACK_HOSTS=
OWAFS_CALLBACK_INTERNAL_HOSTS=
EOF
chmod 600 .env
~~~

Buat berkas ini hanya untuk instalasi baru. Untuk volume lama, pertahankan kata sandi dan kunci yang sesuai. Simpan salinan rahasia dalam pengelola rahasia. Kunci media harus tetap tersedia untuk membaca data lama.

Isi OWAFS_CALLBACK_HOSTS dengan host dan port callback APDERIS yang disetujui, misalnya api.example.com:443. Daftar kosong menolak callback. Untuk tujuan internal, isi juga OWAFS_CALLBACK_INTERNAL_HOSTS sesuai kebijakan jaringan.

## 4. Jalankan staging dengan HTTPS

Definisikan fungsi berikut pada setiap sesi terminal.

~~~bash
ndc() { sudo docker compose -f compose.yaml -f compose.caddy.yaml "$@"; }
ndc config --quiet
ndc up -d --build --wait gateway
ndc up -d caddy
ndc ps
curl -fsS https://whatsapp.apderis.com/readyz
~~~

Caddy meminta sertifikat otomatis setelah DNS dan akses port benar. Periksa ndc logs --tail 100 caddy jika HTTPS belum tersedia. Sertifikat tersimpan di volume caddy_data. Jalur /docs diblokir dari internet dan dashboard admin dibatasi IP. Reverse proxy mendukung WebSocket.

Staging ini memakai koneksi database internal tanpa TLS dan belum memenuhi konfigurasi produksi. Gunakan nomor WhatsApp uji khusus.

## 5. Aktifkan dashboard admin

Jalankan generator interaktif dari kode proyek.

~~~bash
sudo docker run --rm -it -v "$PWD:/src" -w /src golang:1.27-alpine go run ./cmd/admin-credentials
~~~

Masukkan sandi minimal 12 karakter. Salin hash dan secret TOTP hasilnya ke .env secara aman. Simpan hash dengan tanda kutip tunggal agar karakter dolar tetap utuh. Masukkan secret TOTP ke aplikasi autentikator melalui perangkat tepercaya.

Atur juga nilai berikut di .env.

~~~dotenv
OWAFS_ADMIN_USER=operator
OWAFS_ADMIN_ALLOWED_IPS=IP_PUBLIK_OPERATOR/32
OWAFS_ADMIN_EDGE_CIDRS=IP_PUBLIK_OPERATOR/32
OWAFS_ADMIN_TRUSTED_PROXIES=172.30.88.2/32
~~~

Gunakan /128 untuk satu alamat IPv6. Ganti placeholder dengan IP sebenarnya. Jaringan proxy menggunakan subnet 172.30.88.0/29. Bila bertabrakan dengan jaringan VPS, sesuaikan alamat di compose.caddy.yaml dan daftar trusted proxy secara konsisten.

~~~bash
ndc up -d --wait gateway
ndc up -d caddy
~~~

Buka https://whatsapp.apderis.com/admin dari IP yang diizinkan. Tanpa konfigurasi admin, panel tetap nonaktif.

## 6. TLS PostgreSQL dan mode produksi

Siapkan sertifikat pada komputer tepercaya dengan OpenSSL. CA ini khusus database. Simpan kunci CA di luar VPS dan repository. Contoh berikut membuat sertifikat server untuk nama DNS internal postgres.

~~~bash
umask 077
openssl req -x509 -newkey rsa:3072 -sha256 -days 3650 -nodes \
  -keyout ca.key -out ca.crt -subj "/CN=OWAFS Database CA"
openssl req -new -newkey rsa:3072 -nodes -keyout server.key \
  -out server.csr -subj "/CN=postgres"
printf 'subjectAltName=DNS:postgres\nextendedKeyUsage=serverAuth\n' > server.ext
openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key \
  -CAcreateserial -days 365 -sha256 -extfile server.ext -out server.crt
~~~

Buat direktori secrets/postgres/ di proyek VPS dengan izin 700. Salin hanya ca.crt, server.crt dan server.key melalui SSH ke direktori itu. Di VPS jalankan:

~~~bash
chmod 700 secrets secrets/postgres
chmod 600 secrets/postgres/server.key
chmod 644 secrets/postgres/ca.crt secrets/postgres/server.crt
~~~

Pastikan Docker dapat membaca berkas tersebut. Overlay TLS memasang sertifikat ke PostgreSQL, memaksa koneksi TCP TLS dan mengaktifkan verifikasi CA untuk gateway, Flyway dan provision. Untuk database yang sudah ada, buat backup dan uji pemulihan sebelum beralih.

Pastikan OWAFS_MEDIA_KEY sudah terisi dan tersimpan aman. Jalankan dengan ketiga berkas berikut. Fungsi ini juga harus didefinisikan ulang pada sesi terminal baru.

~~~bash
pc() { sudo docker compose -f compose.yaml -f compose.caddy.yaml -f compose.db-tls.yaml "$@"; }
pc config --quiet
pc up -d --build --wait gateway
pc up -d caddy
pc ps
curl -fsS https://whatsapp.apderis.com/readyz
~~~

Overlay menetapkan OWAFS_ENV=production pada gateway. Jangan menjalankan kembali dengan fungsi staging setelah beralih. Pantau masa berlaku sertifikat dan rotasi sebelum kedaluwarsa.

## 7. Integrasi APDERIS

Daftarkan aplikasi melalui akun administrator database. Contoh Bash berikut menampilkan API key sekali. Jalankan di terminal privat dan simpan hasil ke pengelola rahasia backend APDERIS.

~~~bash
set +x
key="owafs_$(openssl rand -hex 32)"
digest=$(printf %s "$key" | sha256sum | cut -d' ' -f1)
printf "INSERT INTO gateway.applications(name, key_hash) VALUES (:'app', decode(:'digest', 'hex'));\n" |
  pc exec -T postgres psql -Xq -v ON_ERROR_STOP=1 -U owafs_admin -d owafs \
    -v app=apderisv2 -v "digest=$digest"
printf '%s\n' "$key"
unset key digest
~~~

Untuk staging gunakan ndc sebagai pengganti pc. Nama aplikasi harus unik. Jangan simpan API key di browser atau Git.

Konfigurasikan URL gateway dan API key di backend APDERISv2. Lihat [panduan integrasi](integrasi-gateway-apderis.md). APDERISv2 dideploy terpisah sesuai konfigurasi hostingnya. Sinkronkan tenant, tetapkan kuota, lakukan pairing QR/kode dengan nomor uji dan uji pesan dua arah. Periksa inbox, WebSocket, webhook serta antrean.

## 8. Backup dan pemulihan

Buat identitas age pada komputer pemulihan tepercaya dengan age-keygen -o identity.txt. Simpan kunci privat di luar VPS. Gunakan recipient publik yang dicetak oleh perintah tersebut.

~~~bash
export OWAFS_BACKUP_RECIPIENT='age1GANTI_DENGAN_RECIPIENT'
export OWAFS_BACKUP_DIR='/var/backups/owafs'
sudo install -d -m 700 -o "$(id -un)" "$OWAFS_BACKUP_DIR"
sudo env OWAFS_BACKUP_RECIPIENT="$OWAFS_BACKUP_RECIPIENT" \
  OWAFS_BACKUP_DIR="$OWAFS_BACKUP_DIR" bash deployments/backup.sh
~~~

Skrip menghasilkan dump database dan arsip media terenkripsi. Salin keduanya ke penyimpanan di luar VPS. Simpan juga kunci media dan konfigurasi secara aman. Jadwalkan backup dengan cron atau systemd sesuai target pemulihan satu jam, dengan pemantauan kegagalan dan retensi.

Pada lingkungan pemulihan terisolasi yang memiliki Docker dan age:

~~~bash
export OWAFS_BACKUP_IDENTITY=/lokasi/aman/identity.txt
bash deployments/restore-drill.sh /lokasi/owafs-TIMESTAMP.age
~~~

Latihan memakai container tanpa jaringan. Sertakan berkas .media.tar.age pasangannya. Uji pemulihan layanan lengkap secara terisolasi sebelum peluncuran.

## 9. Operasi dan pembaruan

~~~bash
pc ps
pc logs --tail 100 gateway
pc logs --tail 100 caddy
sudo docker stats
df -h
~~~

Sebelum pembaruan, buat backup dan verifikasi rencana pemulihan. Lalu:

~~~bash
git pull --ff-only
pc config --quiet
pc up -d --build --wait gateway
pc up -d caddy
curl -fsS https://whatsapp.apderis.com/readyz
~~~

Gunakan ndc untuk staging. Jangan menjalankan docker compose down -v karena menghapus volume. Migrasi berjalan saat startup dan dapat memengaruhi opsi rollback.

## 10. Pemeriksaan sebelum produksi

- Verifikasi HTTPS, pembatasan admin, MFA, callback dan koneksi WebSocket.
- Uji pairing dan pengiriman nyata dengan nomor uji, termasuk restart dan reconnect.
- Uji backup di luar VPS dan pemulihan, ukur waktu pemulihan.
- Uji kapasitas bertahap dan pantau RAM, disk, latensi serta antrean.
- Aktifkan pemantauan, enkripsi disk dan pembaruan keamanan VPS. Persetujuan rilis produksi tetap diperlukan.
