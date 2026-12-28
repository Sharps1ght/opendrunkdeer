# Custom DrunkDeer Driver CLI

Please, visit [original repository](https://github.com/2xxn/cli-drunkdeer) for additional info.

## Build Dependencies

You need `gcc`, `CGO_ENABLED=1`, and X11 development libraries:

```bash
# Debian/Ubuntu
sudo apt install libudev-dev libgl1-mesa-dev libxrandr-dev libxinerama-dev libxcursor-dev libxi-dev libxext-dev
# Fedora
sudo dnf install systemd-devel mesa-libGL-devel libXrandr-devel libXinerama-devel libXcursor-devel libXi-devel libXext-devel
# Arch
sudo pacman -S mesa libxrandr libxinerama libxcursor libxi libxext
# Nix
nix-shell -p mesa libxrandr libxinerama libxcursor libxi libxext
```

## Building

```bash
git clone https://github.com/Sharps1ght/opendrunkdeer
cd opendrunkdeer
make
```

This produces a single `drunkdeer` binary with both CLI and GUI modes. On Windows, starting the .exe just opens the GUI. On Wayland, ```make``` auto-detects your display server and builds with Wayland support. To force a Wayland build: ```make wayland```.

## udev Rules

By default, HID devices require root access. Install the udev rules once to let your user account talk to the keyboard directly:

```bash
# Run these from the project root (where the etc/ directory lives)
sudo cp etc/udev/rules.d/99-drunkdeer.rules /etc/udev/rules.d/99-drunkdeer.rules
sudo udevadm control --reload-rules && sudo udevadm trigger
```

Create the `plugdev` group if it doesn't exist, then add your user and **log out and back in**:

```bash
sudo groupadd -f plugdev
sudo usermod -aG plugdev $USER
```

To make sure the utility works, **unplug and replug the keyboard** for the rule to take effect.

## Usage

On Windows, put profile `.json` files next to `drunkdeer.exe`. The GUI and CLI look there even when launched from a different directory. On Linux, profiles are stored in `~/.config/drunkdeer`.

```bash
drunkdeer list                      			# list connected devices
drunkdeer profiles                  			# list saved profiles
drunkdeer load <MyProfile>          			# load a profile
drunkdeer import path/to/config.json			# import a config
drunkdeer gui                       			# launch the graphical configurator
drunkdeer gui --debug                           # log GUI and keyboard diagnostics
drunkdeer gui -model G60/G65/G75/A75			# override automatic model detection
drunkdeer set <section> <subsection> <value>    # apply a setting according to .json (e.g. 'drunkdeer set light sequence 19)
```

Use `--debug` (or `-d`) with the GUI or CLI, for example `drunkdeer gui --debug` or `drunkdeer --debug list`. Each debug launch starts a fresh `debug.log` next to `drunkdeer.exe` on Windows or at `~/.config/drunkdeer/debug.log` on Linux. GUI previews and Apply commands share the session log. Go runtime crash reports append to `crash.log` in the same directory. Without the flag, both logs are left untouched.

Hover over **Theme** in the upper-right corner to choose **System** (default), **Light**, or **Dark**. The theme changes immediately and is remembered across launches, independently of keyboard profiles.

Each key shows its actuation point in millimeters below the key name. With Rapid Trigger enabled, **RT Down** appears at the bottom left and **RT Up** at the bottom right. These are the current profile’s effective values, including overrides and firmware travel limits. They update as you edit, before you click **Apply**.

Click or drag over keys to select them, or use **WASD**, **All keys**, **Characters** (A–Z), **Numerals** (0–9), or **Functional** (controls, modifiers, navigation and function keys). Clicking a group selects any missing keys. If the entire group is already selected, clicking it deselects just that group. **Clear** deselects everything.

Opening the GUI displays the saved lighting without sending it to the keyboard. The keyboard previews lighting one second after selecting a profile with lighting or making a lighting edit. In **Custom Light**, select keys and use **Color...** to preview a color. **Cancel** restores their previous colors.

The `light` section is optional. When it is absent, switching profiles keeps the lighting shown in the editor, and **Apply** or `load` sends no lighting commands. **Save** omits inherited lighting until you edit it. Explicit **Off** and effects such as **Rainbow** are saved settings even without a color value. The `turbo` setting is independent.

Clicking **Turbo** immediately switches the keyboard's Turbo mode while preserving its current Rapid Trigger setting. After the keyboard confirms the switch, the GUI sends **Custom Light** with one hex color for the whole keyboard, or restores the previous effect when Turbo is turned off. Opening or selecting a profile does not switch Turbo. Use **Apply** to activate the selected profile's Turbo setting.

**Apply** sends a snapshot of the current profile in the background. You can keep editing and use **Save** while the button shows **Applying…**. After a successful write, **Applied ✓** appears briefly if the editor still matches the snapshot. Click **Apply** again to send later edits. Lighting previews resume automatically after the write.

Turbo switches also run in the background. During either operation, the GUI temporarily disables **Apply**, **Turbo**, **Test keys**, profile selection and deletion. If you close the window, the app waits for the write to finish.

### Verifying keyboard writes

OpenDrunkDeer waits for the keyboard to acknowledge each chunk of actuation, RT Down and RT Up settings before sending the next one. This prevents a slow write from being interrupted by the next group of settings. With `--debug`, a full profile application logs nine `B6 acknowledged` entries, including the operation, chunk number and response time.

After all writes finish, **Apply** and `load` read back the Turbo and Rapid Trigger switches. The `Profile verified` message confirms these two switches; the keyboard does not provide independent readback of per-key distances. If an acknowledgment is missing or mismatched, or final verification fails, the app reports an error and leaves `.state.json` unchanged. The keyboard may already have accepted some changes.

### Official web driver profiles

> [!NOTE]
> The official web driver's performance profile exports do not include lighting effects or colors. OpenDrunkDeer keeps your current lighting when you select one of these profiles. To match the web driver, set the effect and colors in OpenDrunkDeer, then click **Save**.

Place an official `.json` export in the profile directory and select it in the GUI, or use `drunkdeer load` with its name or absolute path. Both detect the `keys_array` format and convert it in memory. Selecting or applying the profile leaves the original file intact. **Save** replaces it with an OpenDrunkDeer profile, so keep a copy if you need the original for the web driver. `drunkdeer import path/to/export.json` writes a converted profile directly to the profile directory.

The converter ignores unnamed slots when calculating defaults and preserves explicit zero values for Rapid Trigger. The GUI also carries over Turbo and remaps when the export omits them. The `preserveRemap` flag tells **Apply** and `load` to leave hardware mappings alone until you edit a mapping.

### CLI state

After **Apply** or `drunkdeer load` completes successfully, `.state.json` records the profile used for subsequent `set` commands. This matters because per-key adjustments send a whole firmware row. If the file is corrupt or belongs to a different keyboard model, `set` stops before sending changes. Load a matching profile to rebuild the state. If saving state fails after the keyboard has already changed, resolve the file error and reload the profile before using `set`.

### Testing keys

Click **Test keys** to start a session. The yellow number shows physical travel in millimeters, including zero at rest. **Teal** means the key has moved but is calculated as released. **Green** means it is calculated as pressed. With Rapid Trigger enabled, a key can switch between these colors without returning to rest.

The sidebar keeps two independent histories, each with the latest 200 timestamped events:

- **OS** shows presses and releases received by the focused window from any keyboard, ignoring automatic repeats. Remapped keys may appear under a different name.
- **Calculated** estimates presses and releases from sampled travel and the editor's per-key settings, including unapplied edits. Rapid Trigger release is measured from the deepest position, and reactivation from the shallowest position since release. Samples can miss fast movements, so these estimates do not confirm firmware behavior.

Switching histories does not change the key colors. Uncheck **Poll travel** to stop travel sampling and calculations while continuing to record OS events.

**Pause** stops testing and keeps the results. Switching away from the app also pauses testing; click **Resume** to continue. **Clear** resets the history. **Stop testing** returns to the editor and discards the session. Events and travel samples stay in memory and are excluded from `debug.log`.

**NOTE:** ```color(s)``` are NOT RECOMMENDED to be set via ```drunkdeer set``` due to the way configuration is handled.

## Config File structure

Speed and brightness must be between 0 and 9 inside of .json (where 9 is max), direction must be 0, 1 or 2.

Actuation and Rapid Trigger distances are stored in millimeters. The keyboard's firmware determines the wire units. Run `drunkdeer --debug list` to see the detected scale and adjustment step.

| Firmware | Actuation | RT Up | Step |
|---|---|---|---|
| Legacy | 0.2–3.3 mm | 0–3.1 mm | 0.1 mm |
| G60 ≥ 0.021, G65 ≥ 0.019, G75 ≥ 0.013, A75 ≥ 0.035, A75 Pro ≥ 0.017 | 0.2–2.0 mm | 0–2.0 mm | 0.01 mm if advertised, otherwise 0.1 mm |

RT Down starts at zero and is limited to the RT Up maximum minus the key's actuation point, with a floor of zero. For example, on G60 firmware 0.020, a 2.9 mm actuation leaves 0.2 mm for RT Down. Group edits use the smallest available travel in the selection. Changing one direction on a key inherits the other direction from the defaults unless the key already has an override. A stored zero is an explicit value.

```json
{
    "model": "G60",
    "turbo": false,
    "defaultActuation": 2.0,
    "rapidTrigger": {
        "enabled": false,
        "defaultDownstroke": 0.0,
        "defaultUpstroke": 0.0
    },
    "light": {
        "enabled": true,
        "direction": 0,
        "speed": 5,
        "brightness": 9,
        "sequence": 5, 
        "color": "#FFFFFF",
        "colorTurbo": "#FF00FF",
        "colors":   {
            "W": "#FF0000", 
            "A": "#FF0000", 
            "S": "#FF0000", 
            "D": "#FF0000"
        }
    },
    "actuationPoints": {
        "W": 0.2,
        "A": 0.2,
        "S": 0.2,
        "D": 0.2,
        "CAPS": 2.0
    },
    "rapidTriggers": {
        "W": [0.2, 0.2],
        "A": [0.2, 0.2],
        "S": [0.2, 0.2],
        "D": [0.2, 0.2]
    },
    "remap":    {
        "Default":  {
            "W": "S",
            "A": "D",
            "S": "W",
            "D": "A"
        },
        "Fn":   {
            "1": "F1",
            "2": "F2",
            [...]
        },
        "Menu": {
            "1": "NUM1",
            "2": "NUM2",
            [...]
        }
}
```

For tables of actions and keys refer to [mapping tables](/mapping.md). It is only made for G60 for now, but it should overlap with the rest of Drunkdeer keyboards.
List of character names and color sequences can be found in [this file](https://github.com/Sharps1ght/opendrunkdeer/blob/main/driver/consts.go)
