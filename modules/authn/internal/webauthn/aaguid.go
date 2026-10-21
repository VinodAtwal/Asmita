package webauthn

import "strings"

// aaguidNames is a small in-code map of well-known authenticator model AAGUIDs
// (026d §7.5). It is data, not a dependency: the FIDO MDS is NOT bundled (its
// licence forbids redistribution and it excludes synced passkeys), so this map
// is deliberately partial — unknown AAGUIDs resolve to "" and the caller renders
// "unknown". Extended by editing this map.
var aaguidNames = map[string]string{
	"ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4": "Google Password Manager",
	"adce0002-35bc-c60a-648b-0b25f1f05503": "Chrome on Mac",
	"08987058-cadc-4b81-b6e1-30de50dcbe96": "Windows Hello",
	"9ddd1817-af5a-4672-a2b9-3e3dd95000a9": "Windows Hello",
	"6028b017-b1d4-4c02-b4b3-afcdafc96bb2": "Windows Hello",
	"dd4ec289-e01d-41c9-bb89-70fa845d4bf2": "Apple iCloud Keychain (Managed)",
	"fbfc3007-154e-4ecc-8c0b-6e020557d7bd": "Apple iCloud Keychain",
	"531126d6-e717-415c-9320-3d9aa6981239": "Dashlane",
	"bada5566-a7aa-401f-bd96-45619a55120d": "1Password",
	"f8a011f3-8c0a-4d15-8006-17111f9edc7d": "Yubico YubiKey 5 (Security Key)",
	"ee882879-721c-4913-9775-3dfcce97072a": "Yubico YubiKey 5 NFC",
	"fa2b99dc-9e39-4257-8f92-4a30d23c4118": "Yubico YubiKey 5 NFC",
	"2fc0579f-8113-47ea-b116-bb5a8db9202a": "Yubico YubiKey 5 NFC (Bio)",
	"73bb0cd4-e502-49b8-9c6f-b59445bf720b": "Yubico YubiKey 5 (FIPS)",
	"c1f9a0bc-1dd2-404a-b27f-8e2907e56aa0": "Yubico YubiKey 5 NFC (FIPS)",
	"d8522d9f-575b-4866-88a9-ba99fa02f35b": "Yubico YubiKey Bio",
	"6d44ba9b-f6ec-2e49-b930-0c8fe920cb73": "YubiKey 5 NFC (Canoe)",
	"a25342c0-3cdc-4414-8e46-f4807fca511c": "Yubico Security Key NFC",
	"b92c3f9a-c014-4056-887f-140a2501163b": "Yubico Security Key NFC",
	"34744937-e4ab-49e4-8269-2f2e0bd0a8ce": "Feitian ePass FIDO",
	"12ded745-4bed-47d4-abaa-e713f8ae1e40": "Feitian AllinOne",
	"d384db9c-a7f3-4319-ae9b-a147500ae03c": "Feitian ePass FIDO-NFC",
	"9f77e279-a6e2-4d58-b700-31e5943c6a98": "HyperFIDO (USB)",
	"53414d53-554e-0000-0000-000000000000": "SoloKeys Solo Tap",
	"8876631b-d4a0-427f-5773-0ec71c9e0279": "SoloKeys Solo Tap (USB)",
}

// aaguidName resolves a canonical AAGUID UUID string to a human model name, or ""
// when unknown. Comparison is lowercased (the store renders canonical lowercase).
func aaguidName(id string) string {
	if id == "" {
		return ""
	}
	return aaguidNames[strings.ToLower(id)]
}
