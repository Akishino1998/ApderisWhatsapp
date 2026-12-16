package config

import (
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Port uint16
}

func Load() (Config, error) {
	raw := os.Getenv("OWAFS_PORT")
	if raw == "" {
		return Config{Port: 8080}, nil
	}

	port, err := strconv.ParseUint(raw, 10, 16)
	if err != nil || port == 0 {
		return Config{}, errors.New("OWAFS_PORT harus berupa angka desimal 1–65535")
	}
	return Config{Port: uint16(port)}, nil
}
