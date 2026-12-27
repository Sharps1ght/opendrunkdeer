package drunkdeer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/2xxn/cli-drunkdeer/driver"
	"github.com/fatih/color"
	"github.com/sstallion/go-hid"
)

func DEBUG(format string, v ...any) {
	if !debug {
		return
	}

	ts := time.Now().Format("15:04:05.000")
	if format[len(format)-1] != '\n' {
		format += "\n"
	}
	debugPrefix := color.HiGreenString("[DEBUG %s] ", ts)
	fmt.Fprintf(color.Output, debugPrefix+format, v...)
}

// httpClient bounds profile downloads so a stalled server can't hang the CLI.
var httpClient = &http.Client{Timeout: 30 * time.Second}

// maxProfileSize caps how much of a downloaded profile is read into memory.
const maxProfileSize = 1 << 20

func download(url string) ([]byte, error) {
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch profile from URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status: %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProfileSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if len(body) > maxProfileSize {
		return nil, fmt.Errorf("profile is larger than %d bytes", maxProfileSize)
	}

	return body, nil
}

func isURL(path string) bool {
	return strings.HasPrefix(path, "http") && strings.Contains(path, "://")
}

func getDevice(index int) (*hid.Device, error) {
	devices := FindDrunkDeerDevices()
	if len(devices) == 0 {
		return nil, fmt.Errorf("no devices found")
	}

	if index < 0 || index >= len(devices) {
		return nil, fmt.Errorf("invalid keyboard index: %d", index)
	}

	device, err := hid.OpenPath(devices[index].Path)
	if err != nil {
		return nil, fmt.Errorf("failed to open device: %w", err)
	}

	return device, nil
}

func grabDeviceIdentity(deviceInfo *hid.DeviceInfo, debug bool) (*driver.DDKeyboardIdentity, error) {
	device, err := hid.OpenPath(deviceInfo.Path)
	if err != nil {
		return nil, fmt.Errorf("failed to open device for identity: %w", err)
	}
	defer device.Close()

	controller := driver.NewDrunkDeerController(device)
	defer controller.Close()
	controller.SetDebug(debug)
	identity := controller.GetIdentity()
	if err := controller.ReadError(); err != nil {
		return nil, err
	}
	if identity == nil {
		return nil, fmt.Errorf("keyboard did not respond to the identity request")
	}
	if identity.KeyboardModel == "" {
		return nil, fmt.Errorf("unsupported keyboard model")
	}
	return identity, nil
}

// ConnectedKeyboard probes the same device that the CLI targets by default.
func ConnectedKeyboard(debug bool) (*driver.DDKeyboardIdentity, error) {
	if err := hid.Init(); err != nil {
		return nil, err
	}
	defer hid.Exit()

	devices := FindDrunkDeerDevices()
	if len(devices) == 0 {
		return nil, nil
	}
	return grabDeviceIdentity(&devices[0], debug)
}

// TrackTravel checks the connected model again before starting a live test.
func TrackTravel(ctx context.Context, model string, update func(driver.TravelFrame, driver.Precision)) error {
	if err := hid.Init(); err != nil {
		return err
	}
	defer hid.Exit()
	device, err := getDevice(0)
	if err != nil {
		return err
	}
	defer device.Close()
	controller := driver.NewDrunkDeerController(device)
	defer controller.Close()
	id := controller.GetIdentityContext(ctx)
	if ctx.Err() != nil {
		return nil
	}
	if err := controller.ReadError(); err != nil {
		return err
	}
	if id == nil || id.KeyboardModel != model {
		return fmt.Errorf("could not verify the connected %s", model)
	}
	return controller.TrackTravel(ctx, func(frame driver.TravelFrame) {
		update(frame, id.Precision)
	})
}

func (a *App) getConfig(loadPath string) *Config {
	DEBUG("Loading profile from %s", loadPath)

	if !isURL(loadPath) {
		loadPath = a.resolveProfilePath(loadPath)
	}
	return readConfig(loadPath)
}

func readConfig(source string) *Config {
	var data []byte
	var err error
	if isURL(source) {
		data, err = download(source)
	} else {
		data, err = os.ReadFile(source)
	}
	handleError("Failed to read profile", err)
	config, err := DecodeProfile(data)
	handleError("Failed to parse profile JSON", err)
	return config
}

func (a *App) resolveProfilePath(loadPath string) string {
	if filepath.IsAbs(loadPath) {
		return loadPath
	}

	profilePath := filepath.Join(a.profilePath, loadPath)
	if !strings.HasSuffix(profilePath, ".json") {
		profilePath += ".json"
	}

	return profilePath
}

func handleError(message string, err error) {
	if err == nil {
		return
	}

	color.HiRed("%s: %v\n", message, err)
	os.Exit(1)
}
