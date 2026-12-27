package drunkdeer

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/2xxn/cli-drunkdeer/internal/profiles"
)

// ReadState distinguishes first use from a broken or unrelated row snapshot.
// Only a complete profile load can safely replace an unusable snapshot.
func ReadState(dir, model string) (*Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, ".state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid .state.json: %w", err)
	}
	if cfg.Model != model {
		return nil, fmt.Errorf(".state.json is for %q, connected keyboard is %q", cfg.Model, model)
	}
	// Missing defaults and short RT pairs otherwise silently become zeros.
	var required struct {
		RT struct {
			Down *float32 `json:"defaultDownstroke"`
			Up   *float32 `json:"defaultUpstroke"`
		} `json:"rapidTrigger"`
		Pairs map[string][]*float32 `json:"rapidTriggers"`
	}
	if err := json.Unmarshal(data, &required); err != nil {
		return nil, fmt.Errorf("invalid .state.json: %w", err)
	}
	if cfg.DefaultActuation <= 0 || required.RT.Down == nil || required.RT.Up == nil {
		return nil, errors.New("missing or invalid key defaults in .state.json")
	}
	for name, pair := range required.Pairs {
		if len(pair) != 2 || pair[0] == nil || pair[1] == nil {
			return nil, fmt.Errorf("invalid Rapid Trigger distances for %q in .state.json", name)
		}
	}
	if err := cfg.checkDistances(); err != nil {
		return nil, fmt.Errorf("invalid .state.json: %w", err)
	}
	return &cfg, nil
}

func (cfg *Config) checkDistances() error {
	if cfg.RapidTrigger.DefaultDownstroke < 0 || cfg.RapidTrigger.DefaultUpstroke < 0 {
		return errors.New("negative Rapid Trigger default")
	}
	for name, point := range cfg.ActuationPoints {
		if point < 0 {
			return fmt.Errorf("negative actuation for %q", name)
		}
	}
	for name, pair := range cfg.RapidTriggers {
		if pair[0] < 0 || pair[1] < 0 {
			return fmt.Errorf("negative Rapid Trigger distance for %q", name)
		}
	}
	return nil
}

func (a *App) loadSetState() *Config {
	model := a.controller.GetIdentity().KeyboardModel
	cfg, err := ReadState(a.profilePath, model)
	handleError("Cannot use saved keyboard state; load a matching profile first", err)
	if cfg == nil {
		cfg = &Config{
			Model:            model,
			DefaultActuation: 2,
			RapidTrigger:     RapidTriggerSettings{DefaultDownstroke: 2, DefaultUpstroke: 2},
		}
	}
	if cfg.ActuationPoints == nil {
		cfg.ActuationPoints = make(map[string]float32)
	}
	if cfg.RapidTriggers == nil {
		cfg.RapidTriggers = make(map[string][2]float32)
	}
	cfg.WarnUnknownKeys()
	return cfg
}

const ExitStateSaveFailed = 11

func (a *App) saveSetState(cfg *Config) {
	if err := profiles.WriteJSON(filepath.Join(a.profilePath, ".state.json"), cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Keyboard updated but .state.json could not be saved; reload the profile before using set: %v\n", err)
		os.Exit(ExitStateSaveFailed)
	}
}
