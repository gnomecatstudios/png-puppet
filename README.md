# png-puppet

PNG Puppet turns any set of PNG pictures into a PNGtuber that follows your face. Your phone's camera does the tracking, your PC hosts it, and OBS shows it.

- Upload one picture, then swap in others for talking, blinking and expressions. Several pictures in one spot play as an animation.
- Layers show by face (smile, raised eyebrows, wink...) and by head position (center, turned, up, down, tilted).
- Works with the phone's front or back camera, over your own Wi-Fi. Pair by scanning a QR code.
- Can send the phone's microphone and camera to OBS, but only while you turn them on. Otherwise only tracking results leave the phone.
- Updates itself from GitHub releases or from a zip you already have.

## Build

Needs [Go](https://go.dev/dl/) 1.22 or later.

```
go build -o "PNG Puppet.exe" .
```

## Use

1. Run `PNG Puppet.exe` and leave its window open. If Windows asks about network access, allow it on private networks.
2. With the phone on the same Wi-Fi, scan the QR code. Accept the certificate warning (the PC makes its own certificate), then tap **Start camera**.
3. In OBS, add a Browser source for each of these you want:

| Source | Address | Size |
| --- | --- | --- |
| PNGtuber | `http://localhost:8787/stage` | 1000 x 1000 |
| Phone camera | `http://localhost:8787/camera` | 1920 x 1080 |
| Phone microphone | `http://localhost:8787/mic` | any, tick "Control audio via OBS" |

For the last two, turn on Microphone or Camera under **Send to OBS** on the phone.

Pictures and settings are kept in `%APPDATA%\PNGPuppet`.

## Included libraries

MediaPipe Tasks (Apache 2.0, see `licenses/`) and qrcode-generator (MIT).

## Publish an update

Raise `appVersion` in `update.go`, build, and attach a zip holding `PNG Puppet.exe` to a GitHub release tagged like `v1.2.0`. The updater can only see releases while the repository is public.
