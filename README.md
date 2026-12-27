# omlxtop

See live what [oMLX](https://github.com/jundot/omlx) is doing on your Mac: which model is loaded, what it's reading and writing, how fast, and what that costs in memory, power and heat.

![Prompt tokens run into the model from the left as blue dots, and written tokens come out on the right as orange ones. Below are the requests, memory, a speed chart and the Mac's sensors.](docs/live.gif)

*All pictures here show made-up sample data. Run `omlxtop demo` to get the same on any computer.*

Prompt tokens run in from the left, and written tokens come out on the right. The number of dots follows the speeds that oMLX reports.

## Install

You need a Mac with Apple silicon and oMLX. With [Homebrew](https://brew.sh):

```bash
brew install CharlesJUDITH/tap/omlxtop
```

Ready-made programs are also on the [releases page](https://github.com/CharlesJUDITH/omlxtop/releases): `darwin_arm64` is for the Mac. The `linux` ones have no sensors, but can watch the oMLX of a Mac from another computer with `--url`.

With [Go](https://go.dev/dl/) 1.27 or newer:

```bash
go install github.com/CharlesJUDITH/omlxtop@latest
```

Or build it from a copy of this folder:

```bash
go build -o omlxtop .
./omlxtop
```

omlxtop needs no admin rights and nothing else installed.

If the notes of a release say that it isn't signed, macOS blocks a zip from the browser until you unpack it and run this once:

```bash
xattr -d com.apple.quarantine omlxtop
```

## Use

```bash
omlxtop            # the live view
omlxtop demo       # the same on sample data, on any computer
omlxtop doctor     # what can be read here, and why something is missing
omlxtop --once     # print one picture
omlxtop --json     # one line of JSON for each reading
omlxtop serve      # no screen, but numbers for Prometheus
```

| Key | |
| --- | --- |
| `1` `2` `3` `4` | live, models, history, compare |
| `5` `6` `7` `8` | problems, events, cache, usage |
| `enter` | open a request, on the live and history pages |
| `s` `f` | sort the history, show one model only. On the events page, `f` chooses which |
| `u` | usage of 7 or 30 days |
| `9` `n` | all servers, next server, when there are several |
| `[` `]` | shorter or longer charts, from 1 to 30 minutes |
| `t` | next color theme: ember, reef, signal, paper |
| `p` | hold the picture, while recording goes on |
| `j` `k` | choose a request, or scroll a list |
| `?` | help |
| `q` | quit |

`omlxtop --help` lists the options.

### The key

The live view needs oMLX's **main** API key. omlxtop looks for it in `OMLXTOP_API_KEY`, then `OMLX_API_KEY`, then oMLX's own settings file, so on the Mac that runs oMLX there is usually nothing to set up. If you turned off all authentication in oMLX, no key is needed. A sub key only gives you the totals.

For oMLX on another computer:

```bash
export OMLXTOP_API_KEY=...
ssh -N -L 8001:127.0.0.1:8000 my-mac &
omlxtop --url http://127.0.0.1:8001 --no-mac
```

The tunnel keeps the key from crossing the network in the clear. `--no-mac` leaves out the readings of the Mac, because they would be those of the wrong computer. If oMLX has HTTPS set up, `--url https://...` works without a tunnel. Plain `http://` to another computer works too, but anyone on the way can read the key, and omlxtop warns about it.

### Look into a request

Press `enter` on the live or the history page, then `j` and `k` for the others. You see where the time went, how much of the prompt came from the cache, the energy, and the speed over the whole answer.

![One request opened over the history page: a bar split into waiting, reading and writing time, then prompt size, tokens written, speeds, energy for each token, and a chart of the writing speed from start to end](docs/request.png)

### Find out what's wrong

Page `5` lists what may slow the models down or make requests fail, the most serious first. Each problem says what was measured and what may help. It looks at memory, models that keep being unloaded, refused and repeated failing requests, answers cut at their limit, the cache, the disk, speed, heat and the server itself. The limits are rules of thumb, at the top of `internal/track/problems.go`. `omlxtop --json` has the same list.

![The problems page: each problem in its color, with what was measured and what to try](docs/problems.png)

Page `6` shows what oMLX's log tells: requests with their speed, models loaded and unloaded, memory limits, refused requests, cache errors.

![The events page: a list with time, kind, model and what happened](docs/events.png)

### Cache and past use

Page `7` shows how full the prompt caches are, and for each loaded model what was found there, saved and removed. Page `8` shows the tokens of each hour for 7 days, or of each day for 30, from the record oMLX keeps.

![The usage page: seven days with a cell for each hour, brighter the more tokens there were, and a table of models](docs/usage.png)

### Keep the history

```bash
omlxtop --history ~/omlxtop.csv
```

This adds each finished request to a CSV file. Next time, the history page shows the last 2,000 again, and the compare page counts all of them. The file holds model names, request ids, server names, counts, times and energy. Without the option, nothing is written.

### Compare models

Page `4` puts the models side by side: writing and reading speed, waiting time, and energy for each token. Speeds and waiting times are the middle value of each model's last 1,000 requests. It needs finished requests, so it says more the longer you use `--history`.

![The compare page: one line for each model with its requests, writing and reading speed, waiting time, energy for each token and tokens written](docs/compare.png)

### Get told

```bash
omlxtop --notify
```

A Mac notification comes when a request that took a minute or longer is done, when a request hasn't produced a token for 15 seconds, and when oMLX goes over its hard memory limit. `--notify-after 5m` changes the minute. The first time, macOS may ask whether Script Editor may send notifications, since they go through it.

### Several servers

```bash
export OMLXTOP_API_KEY_1=... OMLXTOP_API_KEY_2=...
omlxtop --url desk=http://127.0.0.1:8000 --url studio=http://127.0.0.1:8001
```

Page `9` lists them all, and `enter` opens one. The names are up to you. A server without a numbered key gets `OMLXTOP_API_KEY`, so set numbered ones if a server shouldn't see the key of another. The Mac's readings are shown only for the oMLX that runs on this Mac at the address in its settings.

### Prometheus

```bash
omlxtop serve                            # http://127.0.0.1:9464/metrics
omlxtop serve --listen 0.0.0.0:9464      # for the whole network
```

The page has no password and names your models, so open it to the network only where that is fine. `--url`, `--history` and `--notify` work here too.

## What it shows, and where it comes from

| Shown | Source |
| --- | --- |
| Loaded models, requests, progress, speeds, queue, memory limit | oMLX's `/admin/api/activity`, twice a second |
| Totals, average speeds, prompt caches | oMLX's `/admin/api/stats`, every 2 seconds |
| Events, first token times, why an answer ended | oMLX's log: its file every 2 seconds, or `/admin/api/logs` every 5 when oMLX runs elsewhere |
| Tokens by hour and day | oMLX's `/admin/api/usage`, every minute |
| All models with their context size | oMLX's `/v1/models/status`, every 15 seconds |
| GPU load and clock, GPU and CPU power | macOS's IOReport counters |
| Power of the whole Mac, temperatures, fans | the Mac's system management controller |
| CPU load, memory, swap, memory pressure | Mach and sysctl |
| Heat | macOS's thermal pressure level |

Some numbers are worked out by omlxtop:

- **Energy for each token** is the power of the whole Mac over the last 15 seconds, divided by the tokens written in that time. Moments in which oMLX also read a prompt, or an answer began or ended, are left out. It includes everything else the Mac was doing.
- **oMLX's working memory** is what oMLX uses beyond the size of its loaded models, such as the prompt cache in RAM.
- **The energy of one request** is shared out by tokens when several write at once. Stretches in which a prompt was read are left out, so it covers a part of the answer.
- **What took the time**: a note says so when waiting or reading prompts took at least half of all requests' time in the last minute. It is measured, not a guess at the cause.
- **History** shows each request as it was last seen. The last few tokens can be missing, because oMLX is asked only twice a second. Once oMLX's log has the request, omlxtop fills in the exact number of tokens, and adds requests that were too short to be seen. The log has no request ids, so model, time and tokens have to agree. The history file is written before that, and keeps what was seen.

A reading that isn't available is left out. omlxtop never shows zero in its place.

![The history page: a list of finished requests with prompt size, waiting time, reading time, tokens written and speed](docs/history.png)

## Private and read-only

- omlxtop only sends GET requests to oMLX. It never loads, unloads or changes anything, and it has no telemetry.
- It never shows, keeps or sends prompts or answers, only counts. At debug level oMLX's log quotes pieces of prompts, so omlxtop takes only numbers and names from lines it knows, and drops the rest. An unknown warning shows as just that.
- The key from oMLX's settings file is only sent to this computer, on the port in that file, and only after the server there has answered like oMLX. Redirects and proxies are never used.
- The key is never shown, logged or written to a file. That includes `doctor`, `--json` and `serve`.
- The sensors run in a process of their own. If a new macOS breaks them, the rest of the screen goes on.

## Limits

- Built against the source of oMLX 0.8.10.dev1 (December 27, 2026). An older oMLX without `/admin/api/activity` works too, as long as `/admin/api/stats` lists the active models.
- The words in oMLX's log can change with any version. A line omlxtop no longer knows is left out, or counts as an unknown warning. A log in JSON isn't read.
- Apple doesn't document IOReport or the controller's sensor names, so readings can disappear with a new macOS. From macOS 27 the CPU power counter can stand still, and CPU power is then left out.
- Temperatures are the average of the sensors that open source tools agree belong to the GPU and the CPU.
- The Mac's readings need Apple silicon. On another computer omlxtop can still watch an oMLX server over the network.

If something looks wrong, run `omlxtop doctor` and put its output in an issue. It holds no key and no model names.

## Others to look at

- [omlx-top](https://github.com/tsureshkumar/omlx-top) (Go) is the closest to this one. It also reads oMLX's log and ranks bottlenecks.
- [omlx-top](https://github.com/athoune/omlx-top) (Rust) and [omlx-top](https://github.com/1010628593/omlx-top) (Python, for speed analysis of single requests).
- [mlxtop](https://github.com/maximpri/mlxtop) (Rust) covers many engines besides oMLX.
- [mactop](https://github.com/metaspartan/mactop) and [macmon](https://github.com/vladkens/macmon) show the Mac without the model.

## Work on it

```bash
go test ./...               # everything that runs on any computer
scripts/test-sensors.sh     # the Mac sensor calls on Linux, against a stand-in
goreleaser release --snapshot --clean   # the downloads in dist/, without publishing them
scripts/pictures.sh         # the pictures in docs/
```

Pushing a tag such as `v0.1.0` makes a release with [GoReleaser](https://goreleaser.com), as `.goreleaser.yaml` says. It's signed and notarized when the repository has the secrets named in `.github/workflows/release.yml`.

`internal/omlx` reads the server, `internal/mac` the sensors, `internal/track` keeps history and works out warnings, `internal/ui` draws, `internal/notify` sends notifications, `internal/prom` writes the numbers for Prometheus, and `internal/demo` is the pretend server.

It builds without Xcode, on any system, because [purego](https://github.com/ebitengine/purego) calls macOS's libraries without C code.

## Thanks

How to call IOReport and the system management controller was learned from [macmon](https://github.com/vladkens/macmon) by vladkens and [mactop](https://github.com/metaspartan/mactop) by Carsen Klock, both under the MIT license. No code was copied. The screen runs on [Bubble Tea](https://github.com/charmbracelet/bubbletea).

omlxtop is an independent project and isn't connected with oMLX.

## License

[MIT](LICENSE). The licenses of the packages inside are in [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
