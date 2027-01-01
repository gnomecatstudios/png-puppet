# png-puppet

PNG Puppet turns any set of PNG pictures into a PNGtuber that follows your face. Your phone's camera does the tracking, your PC hosts it, and OBS shows it.

- Upload one picture, then swap in others for talking, blinking and expressions. Several pictures in one spot play as an animation.
- Layers show by face (smile, raised eyebrows, wink...) and by head position (center, turned, up, down, tilted).
- Works with the phone's front or back camera, over your own Wi-Fi or a USB cable. Pair by scanning a QR code.
- Can send the phone's microphone and camera to OBS, but only while you turn them on. Otherwise only tracking results leave the phone.
- Can float above your other apps in a see-through window (Windows only).
- Updates itself from GitHub releases or from a zip you already have.

## Build

Needs [Go](https://go.dev/dl/) 1.22 or later.

```
go build -o "PNG Puppet.exe" .
```

## Use

1. Run `PNG Puppet.exe` and leave its window open. Your PNGtuber appears on your desktop, and the control page opens in your browser until you have added a picture. After that, right-click the PNGtuber and choose **Settings**, or start PNG Puppet again, to open the page. If Windows asks about network access, allow it on private networks.
2. With the phone on the same Wi-Fi, scan the QR code. Accept the certificate warning (the PC makes its own certificate), then tap **Start camera**.
   To use a cable instead, choose **USB cable** on the control page, plug the phone in, and turn on USB tethering (Android) or Personal Hotspot (iPhone). The page then shows a code for the cable. See below.
3. In OBS, add a Browser source for each of these you want:

| Source | Address | Size |
| --- | --- | --- |
| PNGtuber | `http://localhost:8787/stage` | 1000 x 1000 |
| Stream overlay | `http://localhost:8787/overlay` | 400 x 400 |
| Phone camera | `http://localhost:8787/camera` | 1920 x 1080 |
| One phone camera | `http://localhost:8787/camera?n=1` | 1920 x 1080 |
| Phone microphone | `http://localhost:8787/mic` | any, tick "Control audio via OBS" |

The stream overlay is your PNGtuber in a small square, with optional text, frame and name tag. Set it up under **Stream overlay** on the control page, and use it instead of the PNGtuber source.

For the phone sources, turn on Microphone or Camera under **Send to OBS** on the phone.

### Several cameras

One phone can track your face while others film your desk from different angles.

1. On the first phone, tap **Start camera** and leave Camera off under **Send to OBS**.
2. On each other phone, scan the same QR code and tap **Use this phone as a camera only**. Give the angle a name, and use **Turn upside down** if needed. Each phone keeps its number. In landscape the picture fills the phone's screen. Swipe or tap ✕ to get the buttons back.
3. Pick the angle under **Cameras** on the control page, or press its number there. `/camera` changes to it.

To switch inside OBS, add `http://localhost:8787/cameras` under Docks > Custom Browser Docks. For one OBS scene per angle, use `/camera?n=1`, `/camera?n=2` and so on.

If the camera on screen drops out, another desk camera takes over until it returns. A phone that is tracking your face is only shown when you choose it.

### End the stream

In OBS, open the properties of your PNGtuber or stream overlay source and set **Page permissions** to **Full access to OBS**. While OBS is streaming, an **End stream** button then works on the control page, on the phone and in the camera switcher. Press it twice to end the stream.

The source has to stay loaded, so leave **Shutdown source when not visible** off. Full access lets that page control OBS, so only give it to PNG Puppet's own address.

Any phone paired with PNG Puppet can end the stream. To make phones enter a password first, set one under **Password to end the stream** on the control page. The PC never needs it, so if you forget it, set a new one there.

### USB cable

The cable works through the phone's own tethering, so there is nothing to install on the phone. Some things to know:

- Windows often marks the phone's network as public and blocks it. Set it to **Private network** under Settings > Network & internet > Ethernet.
- An iPhone needs Apple's driver on the PC, which comes with Apple Devices or iTunes.
- While tethered, the PC may use the phone's mobile data. Keep the PC on its usual network. On Android, leave the phone's Wi-Fi on so it shares that instead. An iPhone always shares mobile data, and needs it turned on.
- Face tracking uses the cable. If the phone's microphone or camera doesn't reach OBS that way, put the phone on the same Wi-Fi as well.

On Windows the PNGtuber floats above your other apps. To hide it, right-click it and choose **Hide PNGtuber**. It then stays hidden until you press **Open floating window** under **Always on top** on the control page. Drag it to move it and scroll on it to resize it. **Let clicks go through it** makes it ignore the mouse. Clicks beside the PNGtuber always reach what is underneath. Nothing extra needs to be installed. Games in exclusive full screen cover it, so use borderless or windowed mode.

Pictures and settings are kept in `%APPDATA%\PNGPuppet`.

## Included libraries

MediaPipe Tasks (Apache 2.0, see `licenses/`), qrcode-generator (MIT) and the Go image, text and system libraries with the Go font (BSD, see `licenses/`).

## Publish an update

Raise `appVersion` in `update.go`, push, and publish a GitHub release tagged with the same number, like `v1.4.0`. GitHub then builds the zip and attaches it within a few minutes (see `.github/workflows/release.yml`). The updater can only see releases while the repository is public.
