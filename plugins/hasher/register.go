// Package hasher is the plugins/<name> demo proving the libs/spi PasswordHasher
// seam is plug-and-play (STRUCTURE §4: any end-user-visible seam is proven by a
// plugins/ demo; D011 §8 Q7). It registers a swapped-in marker hasher and makes
// it the registry default without touching any consumer.
package hasher

import (
	"encoding/hex"

	"github.com/VinodAtwal/Asmita/libs/spi"
)

// Name is the registry name this plugin installs.
const Name = "plugin-marker"

// markerHasher is a self-describing stand-in provider. Its PHC algorithm token
// equals Name, so a consumer's verification demux (spi.LookupHasher on the
// token parsed from the stored string) resolves it without special-casing.
type markerHasher struct{}

func (markerHasher) HashPassword(password []byte) (string, error) {
	return "$" + Name + "$" + hex.EncodeToString(password), nil
}

func (markerHasher) VerifyPassword(encoded string, password []byte) (bool, error) {
	return encoded == "$"+Name+"$"+hex.EncodeToString(password), nil
}

// Register installs the marker provider and selects it as the default hasher.
func Register() error {
	if err := spi.RegisterHasher(Name, markerHasher{}); err != nil {
		return err
	}
	return spi.SetDefaultHasher(Name)
}
