.PHONY: all drunkdeer clean deps wayland windows

GO_TAGS ?= $(if $(WAYLAND_DISPLAY),wayland)
WINDOWS_CC ?= x86_64-w64-mingw32-gcc

all: drunkdeer

define version_flags
version="$${VERSION:-}"; \
if [ -z "$$version" ]; then \
	if [ "$$GITHUB_REF_TYPE" = tag ]; then \
		version="$$GITHUB_REF_NAME"; \
	else \
		version=$$(git describe --tags --exact-match --match 'v[0-9]*' HEAD 2>/dev/null || printf devel); \
	fi; \
fi; \
if ! printf '%s\n' "$$version" | grep -Eq '^(devel|v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?(\+[a-zA-Z0-9.-]+)?)$$'; then \
	printf 'Invalid version: %s\n' "$$version" >&2; exit 1; \
fi; \
ldflags="-X github.com/2xxn/cli-drunkdeer/internal/drunkdeer.version=$$version";
endef

drunkdeer:
	@$(version_flags) \
	CGO_ENABLED=1 go build -tags "$(GO_TAGS)" -ldflags "$$ldflags" -o drunkdeer ./cmd/drunkdeer

wayland:
	$(MAKE) GO_TAGS=wayland drunkdeer

windows:
	@$(version_flags) \
	GOOS=windows GOARCH=amd64 CC="$(WINDOWS_CC)" CGO_ENABLED=1 go build -ldflags "$$ldflags" -o drunkdeer.exe ./cmd/drunkdeer

clean:
	rm -f drunkdeer

deps:
	@echo "Debian/Ubuntu: sudo apt install libudev-dev libgl1-mesa-dev libxrandr-dev libxinerama-dev libxcursor-dev libxi-dev libxext-dev"
	@echo "Debian/Ubuntu (Wayland): sudo apt install libudev-dev libgl1-mesa-dev libwayland-dev libxkbcommon-dev"
	@echo "Fedora:        sudo dnf install systemd-devel mesa-libGL-devel libXrandr-devel libXinerama-devel libXcursor-devel libXi-devel libXext-devel"
	@echo "Arch:          sudo pacman -S mesa libxrandr libxinerama libxcursor libxi libxext"
	@echo "Nix:           nix-shell -p mesa libxrandr libxinerama libxcursor libxi libxext"
