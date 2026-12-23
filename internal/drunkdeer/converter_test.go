package drunkdeer

import "testing"

func TestConvertShortStorageName(t *testing.T) {
	for _, name := range []string{"", "abc", "1234567"} {
		cfg := (&DDConfig{StorageName: name}).convertToCLIConfig()
		if cfg.Model != "" {
			t.Fatalf("storagename %q: model = %q, want empty", name, cfg.Model)
		}
	}
	if got := (&DDConfig{StorageName: "xxxx_G60_profile"}).getModelFromStorageName(); got != "G60" {
		t.Fatalf("model = %q, want G60", got)
	}
}
