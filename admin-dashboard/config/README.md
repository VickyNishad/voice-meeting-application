# Admin Dashboard build configuration (public values only)

| File | Environment | API base URL |
|---|---|---|
| `dev.json` | DEV, web / desktop on this PC | `http://localhost:58080` |
| `uat.json` | UAT | placeholder `https://api.uat.invalid`, set the real UAT API URL |
| `prod.json` | PROD | placeholder `https://api.prod.invalid`, set the real production API URL |

Never put secrets here: these values are compiled into the app and readable by anyone.
The app refuses to start (startup check page) if `APP_ENV` is missing, a URL is a
placeholder, or a UAT/PROD URL is not https or points to a local/DEV host.
