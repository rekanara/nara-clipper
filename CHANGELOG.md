# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/). Server, engine, worker images and dashboard share one version (`VERSION`).

## [Unreleased]

## [1.7.0] - 2026-12-29

AI writes the text to post each clip with, silent pauses and "um" go with one click and come back with another, and a clip can open with its strongest sentence. This release includes everything planned for 1.6.0, which was never published.

### Upgrade
- Update both the server and the workers. Texts and clips with an opening hook need a 1.7 worker and wait until one is online; older workers keep making and rendering the rest. The desktop app brings its own.
- Run `migrate` (two migrations, `00009` and `00010`). The desktop app does this on its own.

### Added
- **Post text for every clip**: three title choices, a caption and five hashtags in the language of the video, ready to copy for TikTok, Reels and Shorts. New clips get it on their own once an AI model is connected, with one request per ten clips. **Write again** makes another version for one clip.
- The title panel of the clip editor offers the AI's titles; the one you pick also names the clip.
- **Settings → AI for titles and captions**: pick Claude, OpenAI, OpenRouter or another OpenAI-compatible service, paste a key, **Save & test**. Refused keys, empty accounts and unreachable services are explained in plain words. The Admin page still has the full model chain.
- API: `POST /runs/{id}/clips/{clipId}/text`; clips have `text`, `textStatus` and `textError`, runs have `aiReady`. Worker job kind `llm.write`.
- **Tighten** in the clip editor: finds silent pauses longer than 0.6 seconds and spoken "um/uh", and cuts them one by one or all at once. Every cut can be put back, on its own, from the transcript, or with **Restore all**. A pause with sound in it, such as laughter or a missed word, is only listed: you decide.
- **Opening hook**: one sentence of the clip plays first, then the clip runs as usual. The editor suggests one, picked by the AI model when one is connected, and any sentence of the transcript can be used instead. If its sentence is cut from the clip, the hook goes too.
- Two switches in **Settings** do either for every new clip. Both are off until you turn them on. Tightening never takes a new clip under the shortest length you chose.
- API: clips have `hook` (the suggestion), the editor view has `signalsUrl` and `hookWorkers`, `clipDefaults` has `tighten` and `hook`. The recipe's `hook` is now `{start_ms, end_ms}` in source time or `null`; every older recipe has `null` and stays valid. Workers list `render.hook` in `capabilities.kinds`.

### Changed
- The switch for AI in Settings now covers both picking moments and writing texts for new clips.
- A pause put back in the editor keeps the camera and layout of the moment before it, where it could jump to another face for half a second.

### Fixed
- Making clips again from a video that was processed before AI was connected now lets the AI pick the moments and titles. It used to keep the old ones unless the number or length of the clips changed.
- Copy buttons work when the dashboard is opened over plain http on a local network.
- The results page no longer scrolls sideways on a phone for some videos.
- Clips with many cuts keep picture and sound together to the end.

## [1.5.0] - 2026-12-27

Sharper clips with the right colours, a new clip editor that saves by itself, your own watermark, and a results page you can work from.

### Upgrade
- Update both the server and the workers. Watermarks need a 1.5 worker: clips with one wait until such a worker is online, while older workers keep rendering the rest. The desktop app brings its own.
- Run `migrate` (one migration, `00008`). The desktop app does this on its own.
- Clips you already have stay as they are. Render them again, or make clips from the same video again, to get the sharper picture; nothing is transcribed again. The better editor preview is for videos added from now on.
- `PUT /runs/{id}/clips/{clipId}/recipe` still saves and renders in one step. The dashboard now uses `draft` and `render` instead.

### Added
- **Watermark**: upload a PNG, JPG or WebP (up to 5 MB) and put it in one of nine positions, with its own size and transparency. Set it in **Settings** for every new clip, change or remove it per clip in the editor, or apply it to several clips at once from the results page.
- **Edits save themselves.** Nothing is rendered until you press **Render MP4**, so you can change a clip as often as you like first. A clip with edits that are not in its MP4 is marked **Not rendered**, and downloading asks whether to render it first. If the clip was changed in another window, the editor says so and offers to load that version.
- The results page shows the size of the source video, and says so when it is below 1080p and clips will look soft.
- Results page: select several clips to add a watermark, download or delete them together, and delete a single clip.
- API: `PUT /runs/{id}/clips/{clipId}/draft`, `POST /runs/{id}/clips/{clipId}/render`, `DELETE /runs/{id}/clips/{clipId}`, `POST /runs/{id}/watermark`, `GET` and `POST /watermarks`.

### Changed
- YouTube links are downloaded at up to 1440p when the video has it (1080p before), because a vertical crop of 1080p is only 607 pixels wide. The file is larger and takes longer to prepare; if it is over the size limit, 1080p is used.
- Clips on a Mac are encoded with x264 instead of the hardware encoder: a cleaner picture, but rendering takes about twice as long.
- The clip editor fills the window and works on the video itself: click the title, the captions, the watermark or the picture to change it, and drag the watermark or the camera into place. The transcript is on the left, and the timeline below shows frames of the video with handles to trim the ends. It replaces the tabs.
- The results page shows the clips as cards. Point at one to play it, click to watch it large.

### Fixed
- Clips look sharper. A vertical crop is enlarged to 1080×1920, and that step used to blur it; edges now stay crisp.
- Colours in clips match the source video. They were stored with the wrong colour matrix and without a label, so every player showed them slightly off.
- Top and bottom no longer enlarges a small face more than twice.
- The editor preview uses a 720p copy of the video instead of 540p.
- A clip on the results page plays to the end. It used to start over every few seconds.
- Clips show a picture before you play them in the desktop app and Safari. They used to be black.


## [1.4.0] - 2026-12-26

The desktop app has its own window, says when a new version is out, and shows what a long video is doing.

### Upgrade
- Update both the server and the workers: the download fix is in the server and dashboard, the progress and NVIDIA fixes are in the engine. There are no migrations, and workers from 1.1 on keep working with a 1.4 server.
- Desktop app: install 1.4.0 over the old version. The first start may show the default theme and language once; after that they stay.

### Added
- The desktop app opens in **its own window** instead of a browser tab, with an icon in the Dock or the taskbar. Closing the window keeps clips going; the icon in the menu bar or system tray brings it back, and **Quit** stops everything, after asking when a video is still being processed. The window remembers its size and place.
- Downloads in the window go to your Downloads folder, with **Show in folder** on a Mac. Links to other sites open in your browser.
- The menu has **Open in browser** for those who prefer a tab. The app uses the browser by itself when the window cannot open. On Windows 10 without Microsoft's WebView2, the installer adds it.
- The dashboard says when a new version is out: a bar at the top with a **Download** button for your system's installer in the desktop app, and a link to the upgrade guide on a server (for roles that can manage settings). Closing it hides that version only. The server asks GitHub for the latest release at most once a day and sends nothing about your install; `UPDATE_CHECK=false` turns it off.

### Fixed
- The desktop app keeps the theme, the language, a closed update notice and unfinished uploads after a restart. It used to forget them each time.
- A computer with an NVIDIA card but without the CUDA 12 libraries, such as a Windows PC with only the graphics driver, transcribes on the CPU. It used to pick the GPU anyway. `naraclipper doctor` says which libraries are missing.
- Progress moves while a video is prepared, transcribed and analyzed, and the running step shows its own percentage. It used to stay at 2% for the whole of "Preparing video", which takes many minutes for a long video.
- YouTube links show **Downloading video** as its own step with a percentage. It used to be hidden in "Preparing video".
- A video whose turn has not come says it is waiting for a free worker. Several videos at once all said "Preparing video", although a worker does one at a time.
- The size limit for links is checked against the 1080p file that is downloaded, not a larger format of the same video.
- **Download** on a clip saves the file (`clip-01.mp4`) instead of opening the video in place of the dashboard.
- `worker.log` says which step finished, how long it took, and why one failed.

## [1.3.1] - 2026-12-26

Better framing in podcasts edited from several cameras.

### Upgrade
- Update the workers: the framing fixes are in the engine. 1.3.0 and 1.3.1 servers and workers mix freely, and there are no migrations.
- Clips you already have stay as they are. To get the new framing, make clips from the same video again; it is not transcribed again.

### Fixed
- Top and bottom is used only while both faces are on screen in the same camera shot. In podcasts edited from several cameras, Automatic could show the same person twice or an empty wall; those shots now follow the speaker. Choosing **Top and bottom** yourself works the same way.
- After a camera cut the frame no longer waits for a speaker the new shot does not show; it goes to the face that is there, on the exact frame of the cut.
- The results page no longer runs off the side of a phone screen when the video has a long name.

## [1.3.0] - 2026-12-25

Edit any clip in the dashboard: trim it, cut words out, move the camera, change the layout, fix captions and add a title, with a live preview in the browser. Saving renders only that clip again, and every save is a version you can restore.

### Upgrade
- Workers: update to 1.3 to cut or extend clips in the editor; the engine works out the camera and captions for new parts (`recipe.refit`). A 1.3 server still accepts 1.1 and 1.2 workers, which keep rendering; clips that need refit wait for a 1.3 worker, and the editor says so. The desktop app brings its own 1.3 worker.
- Run `migrate` and then `seed` (`docker compose -f docker-compose.prod.yml run --rm migrate seed`) so the Clipper and Super Admin roles get `recipes.edit`. The desktop app does this on its own.

### Added
- Clip editor tabs (M11c): **Position** shows the whole source picture with what the clip shows of it; drag the box to fix the focus of a part, switch a part's layout (follow the speaker, top and bottom, screen and face, full frame) and pick which faces it uses. **Captions** fixes a word's text, highlights words, and sets the style and position. **Title** puts a title at the start of the clip (2, 3 or 5 seconds or the whole clip, top or middle), or uses the AI title. **History** lists the versions, previews an old one and restores it. Also: undo and redo (Ctrl+Z, Ctrl+Shift+Z), **Split here** to give part of a stretch its own layout or focus, a zoom slider, keyboard shortcuts (Space or K, J, L), caption fixes shown in the transcript (double-click a word to edit it), the engine's caption fonts in the preview, and a warning when no 1.3 worker is online to process new parts.
- Clip editor in the dashboard (M11b): an **Edit** button on each clip opens a page with a live 9:16 preview (crop, layout, captions and title drawn in the browser from the 540p proxy), the transcript around the clip and a timeline. Drag `[` and `]` or the ends of the cut to move the start and end, select words and press Delete to cut them out, or bring them back. **Save & render** re-renders that clip only; new parts get their camera and captions from the engine.
- Clip editor on the server (M11a): every saved recipe is a new version of the clip, kept in a history you can restore from. Endpoints under `/runs/{id}/clips/{clipId}`: `editor`, `recipe` (save), `versions`, `versions/{version}` and `versions/{version}/restore`, behind the new `recipes.edit` permission (granted to the Clipper role). Saving re-renders only that clip, and an older render still running is dropped.
- `recipe.refit` worker stage: when an edit moves or adds cuts, the engine fills camera, layout and caption words for the new parts and keeps your edits on the parts you kept.
- Title overlays render: a `title` overlay in a recipe now draws a title card for its time range.
- The server checks recipes against the same rules as the engine (segment order and length, preset limits, keyframes inside the clip), for AI recipes too.

### Fixed
- `postcss-selector-parser` 7.2.1 in the dashboard build (quadratic selector parsing, a moderate advisory).

## [1.2.0] - 2026-12-20

Nara Clipper as a desktop app (beta) for macOS and Windows: download, open, make clips. No Docker, no terminal, no sign-in.

### Upgrade
- No action needed for server installs. A 1.2 server accepts both 1.1 and 1.2 workers, since the worker contract did not change, so workers can be upgraded later. Analyses from 1.0 and 1.1 are reused as they are.
- Desktop app: download the installer for your system from the assets below and check its SHA-256. The app is not notarized or code-signed yet. On macOS, open it once, then go to **System Settings → Privacy & Security → Open Anyway**. On Windows, choose **More info → Run anyway** in SmartScreen. The dashboard opens in your browser, and the app lives in the menu bar (macOS) or the tray (Windows).

### Added
- Local folder storage: set `STORAGE_DIR` instead of the `MINIO_*` variables and the API keeps uploads, analyses and clips on disk, with its own signed URLs on `STORAGE_LISTEN` (resumable uploads with part checksums, range requests for playback). For single-machine installs and the desktop app.
- Desktop app installers (beta): `nara-clipper-<version>-macos-arm64.dmg` (macOS 13+, Apple Silicon, menu bar app) and `nara-clipper-<version>-windows-x64.exe` (Windows 10 22H2 / 11, per-user install without admin rights). Each bundles PostgreSQL 17, Python 3.12 with the engine, FFmpeg 9.1 and the dashboard, so nothing else needs installing. They are not notarized or code-signed yet: macOS asks once for *Open Anyway* in Privacy & Security, Windows SmartScreen for *More info → Run anyway*. Release notes list their SHA-256. Uninstalling on Windows asks before deleting your videos, clips and database.
- `api desktop`, the desktop app's launcher: runs its own Postgres in a per-user data folder (created on first run, stopped cleanly on quit, recovered after a crash), updates and seeds the database, starts the API and a worker (registered automatically, restarted if it exits, stopped with the app), and shows a tray / menu bar icon to open the dashboard, the data and logs folders, and to quit. Starting it again only opens the dashboard. Once a day it checks GitHub for a newer release and says so in the menu.
- The worker runs on Windows: a stage and its FFmpeg are stopped together there too, and `NARACLIPPER_LIFELINE=stdin` makes a worker stop when the process that started it goes away.
- `APP_MODE=desktop`, the base of the desktop app: listens on 127.0.0.1 only, refuses requests that name another host or come from another site, has no sign-in (the app opens the dashboard with a one-time link), and hides accounts, users and roles. `WEB_DIR` serves the dashboard from the API, and `APP_HOST` sets the bind address.

### Fixed
- `semver` 6.3.2 in the dashboard build (ReDoS in range parsing, a moderate advisory).

## [1.1.0] - 2026-12-15

The camera now follows whoever is talking, and each run gets a layout choice.

### Upgrade
- Upgrade the server and every worker together. A 1.1 server only accepts 1.1 workers, because a 1.0 worker would ignore the layout and the active speaker; an older worker gets `WORKER_VERSION_UNSUPPORTED` with "minimum engine 1.1.0". Analyses made by 1.0 are reused as they are, so existing videos are not transcribed again.
- Workers download the active speaker model (about 3 MB) on first use. For offline workers, cache it beforehand; `naraclipper doctor` reports it when it is missing.

### Added
- The camera follows whoever is speaking. With two or more people on screen, an active speaker model (LR-ASD, MIT, about 3 MB, downloaded once with a checksum) scores each face, and the clip cuts to the speaker instead of holding the largest face. Shots last at least 1.5 s, so short replies don't make it flicker.
- A layout choice per run, in Create clips, the rerun dialog and Settings: **Automatic** (follows the speaker, and puts both faces top and bottom where they talk back and forth), **Follow speaker**, **Top and bottom**, and **Full frame**. Top and bottom works at 9:16 and 4:5; other ratios follow the speaker. Captions sit on the seam between the two faces. A rerun with only a new layout keeps the moments, so no AI call is made. CLI: `naraclipper auto --layout auto|speaker|stack|full`.
- Recipe layout type `stack` with `top` and `bottom` source regions. The change is additive: v1 recipes stay valid.

### Fixed
- A restarted worker no longer waits about 100 s for its old lease to expire: when it registers again, the job its previous process held goes straight back to the queue (the crashed attempt still counts).
- Captions no longer split words Whisper breaks into pieces ("part -time", "14 ,000", "teman -teman"). New transcripts keep the word boundaries, and clips made from older analyses are glued back when their recipe is built, without transcribing again.
- Wide podcast shots with two people in front of a busy backdrop (posters, banners) are no longer taken for a screen recording, which put the clip in the screen + facecam layout. Analyses made before this fix get the right layout when their recipe is built again.
- Choosing the 4:5 aspect ratio no longer fails the whole run: the engine now has a 1080×1350 output for it (the dashboard offered 4:5, but the engine knew only 9:16, 1:1 and 16:9). `naraclipper auto --aspect 4:5` works too.

## [1.0.0] - 2026-12-14

First release: **Nara Clipper Phase 1, the clip engine**. Upload a long video or paste a YouTube link, get vertical clips, download them.

### Engine and CLI (`naraclipper`)
- `analyze`: normalized work copy, word-level transcript (faster-whisper, Indonesian/English mix), scenes, face tracks, audio signals; cached per stage.
- Moment selection with an LLM (Claude or any OpenAI-compatible endpoint) or offline heuristics; clips never cut mid-sentence; titles (unique within a run), hashtags and the pick reason, all in the video's language.
- Automatic reframe that follows faces, basic layouts, 9:16 / 1:1 / 4:5 / 16:9.
- `ClipRecipe` v1: versioned JSON Schema, the only contract between server and engine; generated Pydantic, Go and TypeScript types.
- Deterministic FFmpeg render: word-by-word captions (three presets, bundled OFL fonts), two-pass loudness, platform presets, GPU encode with CPU fallback, SRT export.
- `--llm` takes a comma-separated fallback chain; a model that can't be reached or keeps answering invalid JSON hands over to the next (`W_LLM_FALLBACK`).
- `auto` runs the whole pipeline offline; `doctor` checks the machine; `worker` pulls jobs from a server.

### Server and dashboard
- Go modular monolith; every table has `tenant_id` with Postgres row-level security.
- Resumable multipart uploads straight to S3-compatible storage; video bytes never pass through the API.
- YouTube links with rights confirmation, size/duration limits, and a sandboxed download on the worker.
- Postgres job queue with leases, retries, cancel, fair admission, version checks; worker API with tokens, no public IP needed on the worker.
- One-click flow: live progress (SSE with polling fallback), results with player, MP4 and ZIP (MP4 + SRT + recipe) downloads, retry a failed clip, rerun with other settings without re-transcribing, delete, history.
- Indonesian and English interface, dark (default) and light theme.
- Setup wizard, optional Google sign-in, storage sweeper and retention, orphan artifact cleanup.
- Several AI connections per workspace (Claude-compatible or OpenAI-compatible, cloud or local) with encrypted keys, and a model chain: same priority takes turns per run (round robin), the next priority is the fallback, offline heuristics last. A connection test runs on a worker. Results show which model picked the moments.

### Operations
- Images: `ghcr.io/rekanara/nara-clipper-server`, `-web`, `-worker` (CPU, and `-cuda`), signed with cosign, with SBOMs.
- `api backup` / `api restore --confirm`; automatic backup before `api migrate` when migrations are pending.
- Dependency and image scanning in CI; end-to-end test with a real CPU worker.
- Project site and docs (install, single machine, server + GPU worker, configuration, backup, recipe schema reference), in the separate static repo [rekanara/nara-clipper-site](https://github.com/rekanara/nara-clipper-site).

### Known limitations
- The 90-minute, 10-clip run with a separate GPU worker has not been run yet; the longest verified run is 30 minutes on a CPU worker.
- The CUDA worker image is built and scanned but not yet tested on a GPU.
- Reframe follows the largest face in the clip; active-speaker detection comes in Phase 2.
- A restarted worker waits for its previous lease to expire (about 100 s) before it takes a new job.
