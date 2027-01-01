PNG PUPPET 1.11.0

Start:  double-click PNG Puppet.exe and leave its window open. Your PNGtuber
        appears on your desktop. Right-click it, or start PNG Puppet again, to
        open the settings page in your browser.
        If Windows asks about network access, allow it on Private networks.
Phone:  same Wi-Fi, scan the QR code, accept the certificate warning, Start camera.
Cable:  instead of Wi-Fi, choose "USB cable" on the PNG Puppet page, plug the phone
        in, and turn on USB tethering (Android) or Personal Hotspot (iPhone).
        Then scan the new code. If the phone can't open the page, set its network
        to Private in Windows Settings > Network & internet > Ethernet. An iPhone
        needs Apple Devices or iTunes on the PC. The PC may use the phone's
        mobile data while tethered.
Stop:   close the PNG Puppet window.

OBS: add a Browser source for each of these you want.
  PNGtuber          http://localhost:8787/stage    1000 x 1000
  Stream overlay    http://localhost:8787/overlay  400 x 400, use instead of PNGtuber
  Phone camera      http://localhost:8787/camera   1920 x 1080, below the PNGtuber
  Phone microphone  http://localhost:8787/mic      tick "Control audio via OBS"
The stream overlay is your PNGtuber in a small square. Add text, a frame
or a name tag under "Stream overlay" on the PNG Puppet page.
For the phone sources, turn on Microphone or Camera under "Send to OBS" on the phone.
To track your face with the sharper back camera, tap "Use back camera".
Other phones can film your desk from different angles: scan the same QR code and
choose "Use this phone as a camera only". Pick the angle under "Cameras" on the
PNG Puppet page, or add http://localhost:8787/cameras in OBS under Docks > Custom
Browser Docks. For one scene per angle use /camera?n=1, /camera?n=2 and so on.
On a camera-only phone, tap Landscape 16:9 for YouTube videos (source 1920 x 1080)
or Portrait 9:16 for Shorts (source 1080 x 1920). If the picture comes out upside
down, tap "Turn upside down". Landscape fills the phone's screen: swipe or tap the
X to get the buttons back.

End the stream: in OBS, open the properties of your PNGtuber or stream overlay
source and set "Page permissions" to "Full access to OBS". While OBS is streaming,
"End stream" then works on the PNG Puppet page, on the phone and in the camera
switcher. Press it twice to end the stream. To make phones enter a password
first, set one under "Password to end the stream" on the PNG Puppet page.

Always on top: your PNGtuber floats above your other apps. Right-click it to hide
it, and press "Open floating window" on the PNG Puppet page to get it back.
Drag to move, scroll to resize. "Let clicks
go through it" makes it ignore the mouse. Use games in borderless or windowed mode.

Updating
  From version 1.0: close the old PNG Puppet window, then start this one.
  From 1.1.0 on: open Updates on the PNG Puppet page. "Check for updates" looks
  online, "Install from a file" takes a PNG Puppet zip or exe you already have.
  Pictures and settings carry over either way. They are kept in %APPDATA%\PNGPuppet

Privacy: nothing is recorded, and sound and video never go to the internet.
They leave the phone only while Microphone or Camera says "live", and then go
straight to this PC over your own network. Otherwise the phone sends only the
tracking results (talking, blinking, winking, expression, head position).
The only thing PNG Puppet contacts online is GitHub, to look for updates.

Rebuild from the source folder (needs Go):  go build -o "PNG Puppet.exe" .
To publish an update: raise appVersion in update.go, push, and publish a GitHub
release tagged with the same number, like v1.4.0. GitHub builds and attaches the
zip by itself. The repository
address is updateAPI in update.go.

Uses MediaPipe Tasks (Apache 2.0), qrcode-generator (MIT) and Go libraries (BSD).
