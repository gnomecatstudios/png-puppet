# png-puppet

PNG Puppet turns any set of PNG pictures into a PNGtuber that follows your face. Your phone's camera does the tracking, your PC hosts it, and OBS shows it.

- Upload one picture, then swap in others for talking, blinking and expressions. Several pictures in one spot play as an animation.
- Layers show by face (smile, raised eyebrows, wink...) and by head position (center, turned, up, down, tilted).
- Works with the phone's front or back camera, over your own Wi-Fi. Pair by scanning a QR code.
- Camera video never leaves the phone. Only the results go to the PC.

## Build

Needs [Go](https://go.dev/dl/) 1.22 or later.

```
go build -o "PNG Puppet.exe" .
```

## Use

1. Run `PNG Puppet.exe` and leave its window open. If Windows asks about network access, allow it on private networks.
2. With the phone on the same Wi-Fi, scan the QR code. Accept the certificate warning (the PC makes its own certificate), then tap **Start camera**.
3. In OBS, add a Browser source: `http://localhost:8787/stage`, 1000 x 1000.

Pictures and settings are kept in `%APPDATA%\PNGPuppet`.

## Included libraries

MediaPipe Tasks (Apache 2.0, see `licenses/`) and qrcode-generator (MIT).
