# Krasis

Krasis shares a mouse and keyboard between two paired computers. Move across the configured screen edge to control the other computer, then cross back to return. Clipboard sharing is optional and can be turned off without disconnecting input.

Krasis is in preview. The current desktop app supports Windows 11 and Ubuntu Wayland. A separate X11 backend is available for development and testing.

## Install the preview

- **Windows 11 (x64)**. Download the latest Windows Wi-Fi preview ZIP from [GitHub Releases](https://github.com/0disoft/krasis/releases). Extract the entire ZIP to one folder and open `krasis.exe`. Keep the other files beside it. The Windows preview uses a signed update feed.
- **Ubuntu Wayland (amd64)**. Install the latest `krasis-workspace` package from the [signed Ubuntu APT preview](https://github.com/0disoft/krasis/releases/tag/ubuntu-preview-apt), then open Krasis from the app launcher. The package registers a signed APT source for future updates. See the [Linux guide](docs/linux.md) for installation, desktop permissions, and building from source.

On one computer, create a pairing PIN. On the other, find the nearby computer and enter the PIN shown on the first screen. Choose which computer sits on the left or right. Ubuntu may ask you to approve input capture, remote input, or clipboard access. Those approvals are separate from pairing. Clipboard sharing must be enabled on both computers.

## What the preview supports

| Platform or feature | Scope |
| --- | --- |
| Windows to Windows | Keyboard and pointer sharing, with optional text, image, file, and folder clipboard sharing. |
| Ubuntu Wayland and Windows 11 | Keyboard and pointer handoff in both directions when authorized. Optional text and image clipboard sharing. Desktop permissions and permission restoration depend on the installed portal. |
| Linux X11 | Development backend with keyboard, pointer, text, and PNG clipboard sharing. See the Linux guide for requirements and limits. |
| Screen layout | One active display per computer, with left/right handoff. The development-only above/below preview is [off by default](docs/desktop/product-control.md#preview-an-abovebelow-arrangement). Three or more computers are not supported. |
| Protected Windows input | Separate Windows-only installation path. Pre-login input is experimental. |

## Development

The Go resident agent owns input, networking, pairing, and recovery. The Wails/Svelte desktop app and the CLI use the same authenticated local API. See [Architecture](ARCHITECTURE.md), [Development](DEVELOPMENT.md), and the [documentation index](docs/README.md).

Preview checks do not replace physical-device testing for suspend, screen lock, login transitions, high-polling-rate mice, or interactions with security software. See the [product specification](docs/product/02-spec.md) and [risk register](docs/product/03-risk-register.md) for support and validation boundaries.
