# User App build configuration (public values only)

| File | Environment | API base URL |
|---|---|---|
| `dev.json` | DEV, web / desktop on this PC | `http://localhost:58080` |
| `dev-android-emulator.json` | DEV, Android emulator (`10.0.2.2` = this PC) | `http://10.0.2.2:58080` |
| `uat.json` | UAT | placeholder `https://api.uat.invalid`, set the real UAT API URL |
| `prod.json` | PROD | placeholder `https://api.prod.invalid`, set the real production API URL |

For a DEV build on a real phone, copy `dev-android-emulator.json` to `dev-device.local.json`
(git-ignored) and set this PC's LAN IP.

Never put secrets here: these values are compiled into the app and readable by anyone.
The app refuses to start (startup check page) if `APP_ENV` is missing, a URL is a
placeholder, or a UAT/PROD URL is not https or points to a local/DEV host.
