# تكنيك برو: التصميم المعتمد

قرارات المالك (2026-12-29): PS4 فقط الآن، PS5 لاحقاً · العداد حسب اللعبة تلقائياً · لا تشغيل من الإطفاء الكامل.

## Billing by game
- A session opens by itself when a game appears on a console and no session is open.
- Leaving the game stops the clock at the moment the game disappeared. A new game inside the grace window (default 3 min) continues the same session; otherwise the session becomes `ended` (awaiting payment).
- PS4 sleeping ends the session at once. A lost network reply is never treated as leaving the game.
- Apps (YouTube, Netflix, system apps) do not start the clock; a manager can mark any title as not billable.
- Console unreachable: the clock freezes at the last confirmation. Back within 10 min on the same game: the gap counts. Longer: it does not, and the event log says so.
- After an employee ends a session while the game is still open, no new session opens until the game is closed; the card says "running without billing".
- Manual start exists as a fallback when detection does not work.
- amount = max(round_up(ceil(seconds/60) x hourly/60, step), minimum). Play shorter than 60 s in total is dropped.
- The price is copied into the session when it starts.

## Releases
- Owner asked for two small releases built by GitHub Actions: `.exe` and `.apk`.
- The phone can be the main device (runs the engine itself, no PC needed) or a second screen for the shop PC.

## Approaches considered
1. Go service + SQLite + embedded React (chosen): one 10 MB file per platform, same engine on Windows and Android.
2. Node service: 80+ MB runtime, nothing for Android.
3. Electron / Capacitor pair: two different back ends to keep in step.
