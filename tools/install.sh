#!/usr/bin/env bash
# install.sh — build and install the asdf daemon as a systemd user service.
# Run once after cloning. Requires sudo only for the udev rule.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN_DIR="$HOME/.local/bin"
SERVICE_DIR="$HOME/.config/systemd/user"
SERVICE_NAME="asdf-daemon.service"
BINARY_NAME="asdfd"
UDEV_RULE_SRC="$REPO_ROOT/deploy/99-asdf-input.rules"
UDEV_RULE_DST="/etc/udev/rules.d/99-asdf-input.rules"

echo "==> Building daemon..."
cd "$REPO_ROOT"
mkdir -p "$BIN_DIR"
go build -o "$BIN_DIR/$BINARY_NAME" ./deamon
echo "    installed: $BIN_DIR/$BINARY_NAME"

echo "==> Installing systemd user service..."
mkdir -p "$SERVICE_DIR"
cp "$REPO_ROOT/deploy/$SERVICE_NAME" "$SERVICE_DIR/$SERVICE_NAME"
echo "    installed: $SERVICE_DIR/$SERVICE_NAME"

# Add ~/.local/bin to PATH in the user's shell rc file if not already present.
echo "==> Ensuring $BIN_DIR is in PATH..."
RC_FILE=""
PREFERRED_SHELL="$(basename "${SHELL:-}")"
if [ "$PREFERRED_SHELL" = "zsh" ]; then
    RC_FILE="$HOME/.zshrc"
elif [ "$PREFERRED_SHELL" = "bash" ]; then
    RC_FILE="$HOME/.bashrc"
fi

if [ -n "$RC_FILE" ]; then
    PATH_LINE='export PATH="$HOME/.local/bin:$PATH"'
    if ! grep -qF "$PATH_LINE" "$RC_FILE" 2>/dev/null; then
        printf '\n# Added by asdf installer\n%s\n' "$PATH_LINE" >> "$RC_FILE"
        echo "    added to $RC_FILE — run 'source $RC_FILE' or open a new terminal"
    else
        echo "    already present in $RC_FILE"
    fi
else
    echo "    warning: unknown shell '$PREFERRED_SHELL' — add $BIN_DIR to your PATH manually"
fi

# Install udev rule granting this user ACL read access to /dev/input/event*.
# This replaces the 'input' group approach, which doesn't work for user services.
echo "==> Installing udev rule for input device access (requires sudo)..."
sed "s/ASDF_USER/$USER/g" "$UDEV_RULE_SRC" | sudo tee "$UDEV_RULE_DST" > /dev/null
echo "    installed: $UDEV_RULE_DST"

echo "==> Applying udev rules to existing input devices..."
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=input --action=add
echo "    done"

echo "==> Enabling linger (start user services at boot without login)..."
loginctl enable-linger "$USER"

echo "==> Enabling and (re)starting service..."
systemctl --user daemon-reload
systemctl --user enable --now "$SERVICE_NAME"

echo ""
echo "Done. Daemon status:"
systemctl --user status "$SERVICE_NAME" --no-pager
echo ""
echo "Logs:   journalctl --user -u $SERVICE_NAME -f"
echo "Report: asdfd report <dd-mm-yyyy> -o <output.csv>"
