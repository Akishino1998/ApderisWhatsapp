package config

import (
	"errors"
	"net"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	Address                                                                             string
	CallbackHosts, CallbackInternalHosts                                                string
	DBSSLMode, DBRootCert                                                               string
	DBAddress                                                                           string
	Password                                                                            string
	AdminUser, AdminPasswordHash, AdminTOTPSecret, AdminAllowedIPs, AdminTrustedProxies string
	AlertEndpoint                                                                       string
	MediaKey                                                                            string
	MediaDir                                                                            string
}

func Load() (Config, error) {
	local, err := godotenv.Read(".env")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, errors.New("gagal membaca .env")
	}
	value := func(key, fallback string) string {
		v, ok := os.LookupEnv(key)
		if !ok {
			v = local[key]
		}
		if v == "" {
			return fallback
		}
		return v
	}
	port := value("OWAFS_PORT", "8080")
	dbPort := value("OWAFS_DB_PORT", "15432")
	for name, raw := range map[string]string{"OWAFS_PORT": port, "OWAFS_DB_PORT": dbPort} {
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || n == 0 {
			return Config{}, errors.New(name + " harus berupa angka desimal 1–65535")
		}
	}
	password := value("OWAFS_APP_PASSWORD", "")
	if password == "" {
		return Config{}, errors.New("OWAFS_APP_PASSWORD wajib diisi")
	}
	sslMode := value("OWAFS_DB_SSLMODE", "disable")
	if sslMode != "disable" && sslMode != "verify-full" {
		return Config{}, errors.New("OWAFS_DB_SSLMODE harus disable atau verify-full")
	}
	if value("OWAFS_ENV", "local") == "production" && (sslMode != "verify-full" || value("OWAFS_MEDIA_KEY", "") == "") {
		return Config{}, errors.New("produksi memerlukan verify-full dan OWAFS_MEDIA_KEY")
	}
	return Config{
		CallbackHosts:         value("OWAFS_CALLBACK_HOSTS", ""),
		CallbackInternalHosts: value("OWAFS_CALLBACK_INTERNAL_HOSTS", ""),
		DBSSLMode:             sslMode,
		DBRootCert:            value("OWAFS_DB_ROOT_CERT", ""),
		Address:               net.JoinHostPort(value("OWAFS_BIND_HOST", "127.0.0.1"), port),
		DBAddress:             net.JoinHostPort(value("OWAFS_DB_HOST", "127.0.0.1"), dbPort),
		Password:              password,
		AdminUser:             value("OWAFS_ADMIN_USER", ""),
		AdminPasswordHash:     value("OWAFS_ADMIN_PASSWORD_HASH", ""),
		AdminTOTPSecret:       value("OWAFS_ADMIN_TOTP_SECRET", ""),
		AdminAllowedIPs:       value("OWAFS_ADMIN_ALLOWED_IPS", ""),
		AdminTrustedProxies:   value("OWAFS_ADMIN_TRUSTED_PROXIES", ""),
		AlertEndpoint:         value("OWAFS_ALERT_ENDPOINT", ""),
		MediaKey:              value("OWAFS_MEDIA_KEY", ""),
		MediaDir:              value("OWAFS_MEDIA_DIR", ""),
	}, nil
}
