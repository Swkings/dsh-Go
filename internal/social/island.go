package social

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// The same pinned island-v1 verification key as SocialCardCodec. No key
// returned by a card or by the relay is allowed to attest that card.
const islandPublicKey = "qPOy3pq9ZVR54uiU06PxHsQ_PjSh9BO88HUV6u41jO4"

// The Worker signs a serial and DNA bound to one fish ID. A GitHub handle
// is mutable and outside that signature, so it is not part of the badge.
type Island struct {
	SerialNo int64          `json:"serialNo"`
	DNA      map[string]any `json:"dna"`
}

// The order is part of the DNA v1 hash in whale-island-dna.ts.
var islandTraits = [...]struct {
	field  string
	values []string
}{
	{"theme", []string{"cream_studio", "midnight_galaxy", "forest_letter", "sunset_amber", "deepsea_cabin", "sakura_loft"}},
	{"layout", []string{"classic_studio", "window_desk", "cozy_loft", "collector_gallery"}},
	{"windowStyle", []string{"arched_french", "porthole_brass", "bay_lattice"}},
	{"whalePalette", []string{"deepy_royal", "sakura_mochi", "matcha_mint", "taro_lavender", "honey_butter", "glacier_cyan", "midnight_ink", "peach_sunset"}},
	{"whaleAccessory", []string{"starry_cap", "gold_crown", "beret_artist", "sprout_leaf", "sleep_mask"}},
	{"accentPalette", []string{"terracotta_oat", "emerald_brass", "nordic_cobalt", "dusty_rose", "mustard_walnut", "sage_linen"}},
	{"plantStyle", []string{"monstera", "fiddle_cactus", "olive_tree", "bonsai_pine"}},
	{"heroProp", []string{"vinyl_turntable", "brass_telescope", "ship_bottle", "retro_arcade"}},
	{"defaultMood", []string{"night", "sunset", "morning"}},
}

func verifyIsland(raw any, fishID, issuer string) *Island {
	stamp, _ := raw.(map[string]any)
	island := readIsland(stamp, fishID)
	if island == nil {
		return nil
	}
	signature, _ := stamp["workerSignature"].(string)
	key := decode(issuer, ed25519.PublicKeySize)
	message := fmt.Sprintf("dsh.island.v2\n%d\n%d\n%s\n%s", island.SerialNo, stamp["githubId"], stamp["dnaHash"], fishID)
	if key == nil || !ed25519.Verify(key, []byte(message), decode(signature, ed25519.SignatureSize)) {
		return nil
	}
	return island
}

// An unsigned registry response is usable locally but cannot attest a card.
func readIsland(stamp map[string]any, fishID string) *Island {
	if stamp["fishId"] != fishID {
		return nil
	}
	serial, _ := stamp["serialNo"].(int64)
	githubID, _ := stamp["githubId"].(int64)
	_, hasHandle := stamp["handle"].(string)
	traits, _ := stamp["dna"].(map[string]any)
	if serial < 1 || githubID < 1 || !hasHandle || traits == nil || traits["schemaVersion"] != nil && traits["schemaVersion"] != int64(1) {
		return nil
	}
	dna := map[string]any{"schemaVersion": int64(1)}
	spec := []string{"v1"}
	for _, trait := range islandTraits {
		v, _ := traits[trait.field].(string)
		if !slices.Contains(trait.values, v) {
			return nil
		}
		dna[trait.field] = v
		spec = append(spec, v)
	}
	digest := sha256.Sum256([]byte(strings.Join(spec, "|")))
	hash := hex.EncodeToString(digest[:])
	if stamp["dnaHash"] != hash {
		return nil
	}
	return &Island{SerialNo: serial, DNA: dna}
}
