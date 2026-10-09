package hasher

import (
	"runtime"

	"github.com/VinodAtwal/Asmita/libs/spi"
)

// Config carries the shipped KDFs' parameters. ConfigDefault() is the §8 Q1
// baseline. An org never edits this file: either pass its own Config at wiring
// (for the incumbent KDFs) or register its own provider on the spi registry
// (custom name + SetDefaultHasher) — D011 §3.3 plug-and-play contract.
type Config struct {
	Argon2Memory      uint32 // KiB
	Argon2Iterations  uint32
	Argon2Parallelism uint8
	ScryptN           int
	ScryptR           int
	ScryptP           int
	Pbkdf2Iterations  int
}

// ConfigDefault returns the §8 Q1 baseline: argon2id m=131072 KiB (128 MiB),
// t=2, p=NumCPU×2 (capped at the uint8 ceiling); scrypt N=2^17, r=8, p=1;
// pbkdf2-sha256 600000 iterations.
func ConfigDefault() Config {
	return Config{
		Argon2Memory:      131072,
		Argon2Iterations:  2,
		Argon2Parallelism: defaultArgon2Parallelism(),
		ScryptN:           131072,
		ScryptR:           8,
		ScryptP:           1,
		Pbkdf2Iterations:  600000,
	}
}

func defaultArgon2Parallelism() uint8 {
	p := runtime.NumCPU() * 2
	if p > 255 {
		p = 255
	}
	return uint8(p)
}

// Register installs the shipped KDFs (argon2id, scrypt, pbkdf2-sha256) from cfg
// and selects spi.DefaultPasswordHasher. Call exactly once per process, at the
// wiring layer; a duplicate registration errors loudly (registry contract).
func Register(cfg Config) error {
	if err := spi.RegisterHasher(Argon2idName, NewArgon2id(cfg.Argon2Memory, cfg.Argon2Iterations, cfg.Argon2Parallelism)); err != nil {
		return err
	}
	if err := spi.RegisterHasher(ScryptName, NewScrypt(cfg.ScryptN, cfg.ScryptR, cfg.ScryptP)); err != nil {
		return err
	}
	if err := spi.RegisterHasher(PBKDF2SHA256Name, NewPBKDF2SHA256(cfg.Pbkdf2Iterations)); err != nil {
		return err
	}
	return spi.SetDefaultHasher(spi.DefaultPasswordHasher)
}
