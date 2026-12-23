# Daymark fork: native embeds and web views

Status: December 23, 2026 addition, for MCP Apps in Daymark's LLM chat.

- `Embed(id)` marks a container as the place of a platform view.
  `FrameOutputData.Embeds` reports each one's box, the part its clipping
  ancestors leave visible, corners, view zoom, and the `Covers` where floating
  containers painted later are over it; `Covered` means nothing is left.
  `UnderEmbeds` opts decoration out. Core does no platform work.
- Cocoa places views registered with `cocoabackend.AttachEmbed` when the frame
  that placed them is presented, each in a clip view of its own with a hole
  for each cover, which clicks go through too. Views are hidden while
  unplaced, invisible or wholly covered. A click on the Shirei view takes
  keyboard focus back from an embedded view.
- `webview` shows web pages: content only from a custom scheme the app serves,
  every other navigation refused and reported, a non-persistent data store, and
  text messages both ways. A crashed page reloads twice a minute at most, then
  `OnCrash` hears of it. `GesturesReal` tells whether a page that looks clicked
  was, as a script the app runs in it can make it look so. `SetDark` sets the
  theme the page sees.
  - macOS: a WKWebView through purego, placed with `Embed`. `Eval` uses a
    private WebKit method where it exists, because the public one counts as a click.
  - Linux (amd64, arm64): WebKitGTK 4.1 through purego, 2.40 or newer, opened at
    run time, on a GTK thread of its own. The page draws off screen, shows as an
    image in the layout, and gets the input over it as GDK events, so X11 and
    Wayland work alike and floating UI needs no holes. `<select>` lists are drawn
    by Shirei. On Wayland, where only a focused window has the clipboard, a script
    in the page passes copied and pasted text through the app's window. Page
    processes are sandboxed where bubblewrap works. JavaScriptCore takes SIGUSR1,
    and its handlers are changed to run on the signal stack, as Go needs.
  - Elsewhere `New` returns `ErrUnsupported`.
- `CaptureInput` gives a container the wheel while hovered and the keyboard while
  focused, before anything else in the window sees them; `PassScroll` hands
  unused wheel input back. `FillWithImage` shows an image in the current container.
- `SHIREI_DRIVE_INVISIBLE=1` runs driven tests on macOS in real windows that
  cannot be seen, focused or clicked, for views that need a window.

Verify with `go test -run 'TestEmbed|TestCaptureInput' .`. On Linux with
`libwebkit2gtk-4.1-0` and a display, which may be Xvfb or a headless compositor,
run `go test ./webview` under both X11 and Wayland. On macOS run `go run ./webview/example -exit-after 6s
-shots /tmp/wv`, which writes the plain, scrolled and covered states of its
own window (no Screen Recording permission needed).

# Daymark fork: font weights and input fonts

Status: December 22, 2026 addition on top of the v0.10.0 rebase below.

- `UseFontInstances` registers fixed axis settings of a variable font as
  ordinary faces. A variable file otherwise provides only its default weight,
  so macOS's San Francisco had no medium, semibold or bold. Registration is
  opt-in under a family name the caller chooses; existing lookups are unchanged.
- `TextInputAttrs.FontFamilies` and `TextInputConfig.FontFamilies` choose a
  field's fonts. Empty keeps the default fonts.

Verify with `go test -run TestFontInstances .`. The seven `widgets` snapshot
mismatches on this host are the same with and without the change.

# Daymark fork: v0.10.0 patch audit

Status: Verification record for the December 4, 2026 rebase. Inspect Git for
current branch and publication state.

Upstream `master` and tag `v0.10.0` both point to `1a03e95`. The previous
fork tip is `8edb80b`, based on `4fa3f37` (v0.9.0). The rebased stack is
on `upgrade/shirei-v0.10.0`; at verification time local and published
`master` still point to `8edb80b`. Daymark's local builds use the upgrade
through their existing sibling replacement. Release CI uses published
fork `master`.

## Patch decisions

Compared the 30 fork commits with the upstream delta and reviewed the replay
with `git range-diff v0.9.0..8edb80b v0.10.0..HEAD`. Every functional
commit still contributes fork behavior.

| Area | Replay decision |
| --- | --- |
| Text shaping, font matching, bidi, viewport layout, selection, zoom | Retain the fork implementations and coverage. The v0.10.0 text pipeline has no replacements for these patches. |
| Image loading and software blits | Retain header-only sizing and background reads and decoding for interactive images, synchronous headless rendering, caller-known opacity, and rounded-clip row copies. Use upstream's `Post` completion, immutable image registry, and opacity scan. An opacity upgrade publishes a new registry entry with the same pixel generation. |
| Peer windows and pointer hit testing | Retain document-window ownership, native close interception, active focus, title changes, and frontmost content hit testing. Upstream's drive window handles and position reporting coexist with them. On X11, use the same primary-display coordinates for drive positions and pointer placement. |
| Quit, focus reveal, and Cocoa input | Preserve Daymark's deferred-quit handler, oversized-target scroll policy, and ordered Cocoa mouse and shortcut delivery. Upstream v0.9.1 releases the main frame lock before exit cleanup on Cocoa and Wayland. Daymark still needs to defer the quit request while saving. |
| Linux PRIMARY | Retain Wayland and X11 selection publication and an independent transient PRIMARY paste event. Upstream still lacks these paths. |

## Verification

Apple M4 Pro, macOS/arm64, Go 1.27.3. Tested pristine v0.10.0 and the previous
fork in separate checkouts. All changed Go files are formatted.

- Framework `go test -count=1 -skip '^TestSnapshot' ./...` passes. The full
  run has the same 15 image mismatches as the prior fork and pristine upstream.
  The 15 actual PNGs from the previous fork and the rebase are byte-identical.
- Tested all 24 nested modules via upstream's `go.work`. The failed snapshot
  cases and Haystack's `TestDriveGroupedSearch` reproduce on pristine upstream.
  With only the nearest-face lookup disabled through a temporary source
  overlay, all 137 comparable actual PNGs match upstream byte for byte.
  Expected snapshots were kept.
- Focused framework race tests passed for image loading and the opacity
  promise, shaping and fonts, focus and zoom, and Cocoa input and lifecycle.
  Linux/arm64 X11 and Wayland backend test binaries passed in a container,
  including the X11 PRIMARY round trip and both image transports under Xvfb.
- Daymark's full Go suite, Markdown editor/viewer and targeted desktop race
  checks, and Android bridge race tests passed. Desktop Linux/amd64,
  macOS/arm64 and Windows/amd64 builds passed.
- Inspected Daymark's Markdown split, tab drag to split, and task editor
  captures in light and dark. All six matched the previous fork byte for byte.
- The native Cocoa popup harness stopped at its process-local AppKit tab
  preference assertion on both the rebase and pristine upstream. With only
  that assertion bypassed through a temporary test overlay, real-window
  lifecycle, input, and closing the main window from a popup callback passed.
  Manual Daymark drag and IME, live Wayland compositor behavior, and native
  Windows interaction were not exercised.

### Performance

Used identical Daymark sources and awaited the system font scan on both
revisions. Compared four runs in before/after/after/before order, 20 iterations
per scenario. Median headless frame times in milliseconds follow.

| Scenario | Previous fork | v0.10.0 fork |
| --- | ---: | ---: |
| Large editor steady | 6.77 | 6.74 |
| Large editor scroll | 6.25 | 6.47 |
| Large editor overwrite | 17.69 | 17.53 |
| Large editor insertion | 178.12 | 177.06 |
| Large viewer steady / scroll | 0.30 / 0.55 | 0.31 / 0.56 |
| Large fence steady / scroll | 1.87 / 1.34 | 1.90 / 1.38 |
| Expanded diagram general paint / opaque copy | 6.41 / 5.90 | 5.64 / 5.20 |

Safe overwrites still shape one segment per edit. Small frame-time differences
are within the variation of these runs. Use the editor and viewer benchmark
commands in the v0.9.0 audit below to reproduce.

---

# Daymark fork: v0.9.0 patch audit

Status: Verification record for the November 13, 2026 upgrade. Inspect Git for
current branch and publication state. Earlier audits below are historical.

Upstream base: `4fa3f37` (`v0.9.0`, released November 12). Previous local fork:
`c1321ff`, based on upstream `58b0835` (v0.8.0). The original fork is preserved on
`backup/pre-v0.9.0-2026-11-13`; the replay is on `upgrade/shirei-v0.9.0`.
No remote branch was rewritten or pushed by this upgrade.

All 26 fork commits were compared with upstream source, their regression tests,
and Daymark consumers. No functional patch is completely superseded. The old
integration commits retain only their surviving implementation; historical audit
claims are not new verification claims. Diagnostics work was explicitly discarded
by the user and is excluded from this upgrade.

## Desktop tab dragging

Desktop window probes expose the global pointer and frontmost content window for cross-window drags. Cocoa, X11 and Win32 return logical content coordinates and allow a drag overlay to be skipped. Wayland toplevels use source-local input. X11 accepts screen-positioned popup placement.

## Patch decisions

| Previous commit | Contribution | Decision | Evidence / adaptation |
| --- | --- | --- | --- |
| `48e286d` | Resolved-style lookup | Keep | Upstream still scans flattened spans; retain binary paint lookup and run coalescing. |
| `de2c318` | Boundary-event flattening | Keep | Upstream flattening still visits spans at each boundary; keep the ordered event sweep. |
| `ab5fa32` | Per-pass shaping lookup | Adapt | Retain glyph/face memoization and forward style traversal; map both tabs and newlines to the space face. |
| `86368aa` | Reusable shaped segments | Adapt | Upstream has paragraph caches, not edit-reusable segments. Ruby remapping must clone cached glyphs before changing clusters. |
| `840717c` | Bounded large-document caches | Keep | Both large wrapped/unwrapped caches remain limited to two documents. |
| `d5b6768` | Incremental equal-length edits | Adapt | Retain ASCII overwrite reuse and immutable unchanged lines. Edits on lines containing tabs or ruby use full placement. |
| `4dc62e0` | Per-line bidi cache | Keep | Upstream still recomputes bidi after paragraph changes; unchanged-line reuse remains useful. |
| `587360d` | Resolved-span shaping API | Keep | Daymark still passes already resolved spans through the fork API. |
| `359e710` | Viewport text layout | Keep | The new stock text editor does not replace Daymark’s editor or its viewport/full-height API. |
| `88787b5` | Background image reads | Keep | Upstream multi-window image retention does not move file reads out of frame production. |
| `ec4b2e7` | Skip unused decorations | Keep | Retain decoration checks and line-local span handling in the shared row-height/alignment implementation. |
| `1a67b48` | Nearest font face | Keep | Upstream still requests exact aspects. The controlled snapshot comparison isolates this intentional font difference. |
| `b23401d` | Opaque image blits | Keep | Retain caller opacity hints and rounded-clip interior copies alongside upstream transparent canvases. |
| `af5d3b6` | Background small-image decode | Keep | Compressed byte size still does not bound decode cost; headless output remains synchronous. |
| `2d6bd4b` | v0.7 rendering integration | Adapt | Retain line-local paint hashing, epoch invalidation, incremental paint refresh and ordered-pixel adaptation. The reusable paint helper now includes ruby geometry. |
| `ec12db5` | Aligned shaped text | Adapt | Upstream RowHeight is different from horizontal alignment. Preserve both APIs and explicit selection colors. |
| `ac289d1` | Leading and Unicode wrapping | Keep | RowHeight does not replace baseline LineHeight or CJK break opportunities. |
| `536ffef` | Fork agent guidance | Keep | Portable ownership and verification instructions still apply. |
| `53b8a21` | Oversized focus reveal | Keep | Upstream focus reveal still lacks the visible-oversized-target guard. |
| `9405494` | Control-Tab delivery | Adapt | Retain native key-equivalent delivery and pending modifiers; move pending state into each window and preserve AcceptTab behavior. Use the already-locked frame entry in native callbacks. |
| `c82143f` | Quick mouse edges | Adapt | Upstream bit flags preserve one sampled press/release pair but collapse bursts and share one button value. Keep the ordered Cocoa queue, now per window, for distinct primary/secondary edges. |
| `e31cf4a` | Deferred quit | Adapt | The new popup lifecycle does not defer application quit for saving. Intercept main-window close only; auxiliary windows retain upstream close behavior. |
| `873935a` | Nonbreaking references | Adapt | Retain glue across style/font boundaries while incorporating tab-stop and ruby placement. |
| `9a703cf` | Selection alignment | Keep | Selection/decorations must share the aligned glyph origin; row geometry does not supply that offset. |
| `ab5f83d` | v0.8 audit | Historical | Retain as dated evidence below; this section supplies the v0.9 decision and current verification record. |
| `c1321ff` | Whole-view zoom | Adapt | Upstream still has no whole-view magnification. Begin/end zoom at RunFrameFnLocked so both public and native frame entry paths apply it. |

## Integration regressions found and fixed

- Viewport line-box height omitted ruby readings; include the annotation height
  while preserving the caller’s fallback font size. A height regression covers it.
- Ruby source remapping mutated shared segment-cache glyph arrays. Clone the
  glyphs before remapping; preserve document-coordinate segment bounds.
- Incremental ASCII changes before a tab retained obsolete position-dependent
  tab advances. Fall back on affected tab/ruby lines; ordinary safe overwrites
  still reshape one segment and share every unchanged line.
- Native callbacks already hold the new per-window frame lock. Input delivery
  uses `RunFrameFnLocked` there, avoiding recursive locking. Pending keys and
  ordered mouse edges belong to their native window. Tests exercise the locked
  path and delivery isolation between two windows.
- Main-window close delegates to application saving; popup close does not.
  Native selector tests cover deferred termination and an independent popup.
- Daymark exact mouse-action comparisons ignored upstream’s combined press/release
  flags. Consumers now use `MouseAction.Has`; a context-menu regression reproduces
  the missing secondary-click behavior before the change.

## Plain-text performance adaptation

Upstream stores ruby metrics in every segment and additional annotation values
in every glyph. The initial replay materially slowed the large-document editor.
CPU profiles and alternating old/new runs reproduced this. The fork now stores
annotation-only metrics in optional segment metadata, including per-base-glyph
style/size data. Ordinary glyphs retain compact storage; ordinary wrapping skips
annotation placement. Cached annotation metadata is copied before wrap placement.
The complete upstream ruby suite and snapshot attribution verify preserved behavior.

## Verification

Host: Apple M4 Pro, macOS/arm64, Go 1.27.3. Checks run from the relevant
repository; nested modules used a temporary workspace binding every module to
the local framework. No snapshot goldens were updated.

- Framework `go test ./...`: only 15 snapshot image differences (eight controls,
  seven widget images). Every widget actual matches pristine v0.9.0 byte-for-byte.
  Every controls actual matches when only nearest-face resolution is disabled.
  Light/dark controls were inspected; the normal fork retains requested bold faces.
- Framework `go test ./... -skip '^TestSnapshot'`: passes. Focused race checks
  cover shaping/cache/epoch/glue/viewport, images/blits, zoom, native shortcuts,
  pending input in two windows, mouse edge ordering, and main/popup quit.
- All 22 nested modules were tested with the local framework and pristine
  upstream; the same 11 example modules have snapshot failures. Haystack also
  fails `TestDriveGroupedSearch` on both revisions. Other nested modules pass.
  Of 131 comparable root/nested actual PNGs, all 131 match pristine upstream
  when only the fork’s nearest-face selection is disabled. All 131 normal-fork
  images remain byte-identical after the compact ruby metadata adaptation.
- One intermediate full Daymark run reported an empty middle-document drag
  selection. It did not reproduce in ten focused repetitions or three fresh full
  viewer runs on either revision; subsequent full Daymark runs pass. This isolated
  observation is retained here rather than claimed fixed or silently omitted.
- Daymark `go test ./...`: passes. Editor race tests and focused theme,
  typography, tab shortcut, quit and Ask selection/scroll/copy race tests pass.
  Android bridge `go test -race ./...` passes.
- Daymark `make build build-darwin build-windows`: passes for Linux/amd64,
  macOS/arm64 and Windows/amd64. Native Linux/Windows interaction and device UI
  were not run; cross-builds are not interaction coverage.
- Workspace, task editor, split Markdown and Ask previews were rendered and
  inspected in both appearances. Native Cocoa selector/input tests are headless;
  manual live-window gesture/IME smoke remains unverified.
- Changed Go files are formatted; Git whitespace checks pass. Workspace
  documentation validation reports zero errors.

The full framework suite is not green because of the reproduced snapshot
baselines. The full framework race suite is not claimed clean: affected race
checks were run rather than treating the prior audit’s race failures as exemptions.

### Performance

Preserved v0.8 fork and final fork benchmark binaries use the same Daymark
sources, fixture, compiler and font-scan wait. The old viewer sources are supplied
through an overlay because v0.8 has no MouseAction.Has. Editor runs alternate
old/final twice (`-benchtime=20x`); viewer cases use three 20-iteration samples.
These are headless frame-production measurements, not native presentation FPS.
Small timing differences should not be interpreted as significant improvements.

| Editor scenario | Previous fork median | v0.9 fork median |
| --- | ---: | ---: |
| Steady | 6.86 ms | 6.87 ms |
| Scroll | 6.26 ms | 6.23 ms |
| Equal-length edit | 19.54 ms | 17.46 ms |
| Insertion | 181.83 ms | 182.94 ms |

Safe overwrites still reshape one segment. Insertion allocation is approximately
305 MB on both revisions after packing optional metadata (initial replay: 339 MB).
Arbitrary insertions still exceed an interactive 16.7 ms budget, as before.

Viewer medians (previous → final): ordinary steady 0.355 → 0.207 ms, scroll
1.228 → 1.292 ms; large fence steady 1.453 → 1.359 ms, scroll 1.439 → 1.453 ms;
architecture modal general paint 4.284 → 4.462 ms, opaque-copy paint
4.008 → 3.903 ms. No material slowdown is established by these samples.

Reproduce framework and consumer checks:

```sh
# go-shirei/
go test ./...
go test ./... -skip '^TestSnapshot'
go test -race . ./cocoabackend -run 'Test(Resolved|Flatten|Shape|Large|Bidi|Calculate|FontEpoch|Nonbreaking|UseOpaque|Blit|LoadImageDoesNot|LookupClosest|SystemFontParser|Quit|FocusReveal|RevealDelta|ControlFocus|ControlTab|NativeQuit|Pending|PopupClose|Shortcut|Mouse|QuickMouse|SingleMouse|TabStops|Ruby|ViewZoom)'
# daymark-ui/
go test ./...
go test -race ./internal/markdowneditor
go test -race . -run '^Test(SyncTheme|Theme|Typography|WorkspaceTabShortcut|Quit|CmdQ|Hindsight.*(Scroll|Selection|Copy)|WorkspaceTabSecondaryClick)'
go test ./internal/markdowneditor -run '^$' -bench '^BenchmarkMarkdownLargeFileFrame$' -benchmem -benchtime=20x
go test ./internal/markdownviewer -run '^$' -bench '^Benchmark(ViewerLargeDocumentFrame|ViewerLargeSingleFenceFrame|ArchitectureExpandedModalScrollPaint)$' -benchmem -benchtime=20x
make build build-darwin build-windows
python3 scripts/check-docs.py --workspace
```

To reproduce snapshot attribution, replace only the family resolver’s
`LookupClosestFace` call with `LookupFace` through a temporary Go overlay, then
run the same snapshots against this fork and pristine `4fa3f37`. Bind nested
modules through a temporary `go.work`; root `go test ./...` excludes them.

Daymark’s module requirement is v0.9.0 and its sibling replacement remains in
place. CI releases clone published `artworx/go-shirei` master; the local upgrade
branch must be published/coordinated before those releases use these changes.

---

# Daymark fork: v0.8.0 patch audit

Status: Dated verification record. Decisions refer to the source revisions below;
inspect Git for current publication and branch state.

## October 9, 2026: whole-view zoom

`Host.ViewZoom` adds application-owned magnification without requiring native
backends to change their window coordinates. Frame entry converts viewport and
pointer/touch input to layout units; publication converts surfaces, shared glyph
placement, accessibility bounds and IME anchors back to window points. Glyph
bitmap dependencies use the magnified em size. Zero/invalid zoom means 1.
Applications request a next frame when changing zoom during a build; the new
scale takes effect on that next frame. Daymark binds the platform primary
modifier with plus/equal, minus and zero to bounded session-only zoom steps.

Verification: zoom, glyph-run and software-renderer focused tests pass; the
Daymark full Go suite and documentation checks pass. Light/dark desktop
previews at 125% were rendered and inspected. The framework full suite
passes its core package but retains controls/widget snapshot mismatches,
reproduced with the unchanged HEAD sources using a Go overlay. The software
renderer benchmark completes (`-benchtime=1x`, a smoke check only).

## October 9, 2026: v0.8.0 rebase

Upstream: `58b0835` (`upstream/master`, containing release tag `v0.8.0` at
`073d468`). Previous fork: `2bf89e0`, based on upstream `53ac833` (v0.7.0).
The previous fork is preserved on `backup/pre-v0.8.0-2026-10-09`. Local `master`
contains the replayed patches on v0.8.0. Daymark integration is committed as
`2e3b27e`. Nothing has been pushed.

Every fork-only commit was compared against the v0.8.0 source and its tests.
None is completely superseded. "Keep" refers to its surviving contribution,
not to reviving implementation removed by the earlier v0.7.0 adaptation.
The v0.8.0 upstream delta leaves fonts, image loading, resources, Cocoa input,
quit handling and software image rendering unchanged from the fork's upstream
base. Its text changes add explicit selection paint; they do not replace the
fork's shaping and viewport optimizations.

| Previous commit | Decision | Evidence and retained contribution |
| --- | --- | --- |
| `aaa33de` resolved-style scans | Keep | Upstream `styleAt` still walks spans; binary paint lookup and adjacent-run coalescing remain useful. Resolved-span tests pass. |
| `230efc4` boundary-event span flattening | Keep | Upstream `flattenStyleSpans` still visits all spans at each breakpoint. Preserve ordered boundary events and overlapping-style tests. |
| `92eaa7f` per-pass shaping lookups | Keep | Upstream family interning does not supply the fork's forward style traversal or per-rune face/glyph memoization. |
| `c99d1d5` reusable shaped segments | Keep | Upstream has wrapped/unwrapped paragraph caches, with no edit-reusable segment cache. Segment reuse tests pass. |
| `a56a3a8` bounded large-document caches | Keep | Upstream puts all paragraphs in the shared caches. Keep two-entry large wrapped/unwrapped LRUs and their eviction tests. |
| `162760c` incremental equal-length edits | Keep | Upstream reshapes after paragraph-key changes. Conservative ASCII overwrite path, immutable unchanged-line sharing and paint-geometry equality tests remain needed. |
| `55e4693` per-line bidi cache | Keep | Upstream `ParagraphBidi` reruns every line after an edit. Keep the bounded per-line direction cache. |
| `ec65f84` resolved-span entry points | Keep | Upstream's flattened shaping path is private. Daymark still consumes the public resolved-style API. |
| `80cf982` viewport layout | Keep | Upstream builds every line. Daymark's editor requires viewport-only layout with full-document height and ink padding. |
| `f0aba45` asynchronous image reads | Keep | Upstream reads whole files on the frame thread. Keep header-only sizing and background file/pixel work. |
| `e7bf0b4` unused decorations | Keep; adapt helper | Upstream still scans advance bands for unused span decorations. Apply the fork checks in the shared aligned/selection-color implementation. |
| `2052a7e` nearest font face | Keep | Upstream family resolution still asks for exact face aspects. Preserve nearest stretch/style/weight matching and registry invalidation. Font-only source overlays attribute showcase/example differences exactly. |
| `f43dbea` opaque blits | Keep surviving portion | Preserve opacity promises and rounded-clip interior row copies. The v0.7.0 integration already removed old channel-conversion assembly; upstream's ordered-pixel cache remains authoritative. |
| `af8bec6` asynchronous small images | Keep | Upstream decodes images below a compressed-byte threshold synchronously. Small compressed size does not bound decode work; headless snapshots remain synchronous. |
| `8aa84b7` v0.7.0 integration | Keep; adapt helper | Per-line paint-span hashing, font-epoch invalidation, safe incremental paint refresh and ordered-image adaptation still apply. Filtering moves inside the shared helper so explicit-color layout also stays fast. |
| `32e77ce` aligned text | Keep; integrate selection paint | Upstream still lacks explicit shaped-line alignment and aligned cursor mapping. Merge alignment with upstream's literal selection-color API and retain stock input defaults. |
| `65d7b7e` leading / Unicode wrapping | Keep | Upstream lacks the fork's explicit `LineHeight` and CJK break behavior. Leading, wrapping and cache-key tests remain required. |
| `5188118` fork agent guidance | Keep | Portable development and consumer verification instructions are fork maintenance requirements. |
| `7a28bcd` oversized focus reveal | Keep | Upstream `revealDelta` still snaps oversized visible content. Preserve scroll position during selection while retaining reveal of offscreen targets. Keep both upstream focus-indicator tests and fork reveal tests. |
| `72de245` Control-Tab | Keep | Upstream Cocoa lacks the native key-equivalent override and pending-key modifier capture. Preserve plain Tab navigation alongside application shortcuts. |
| `f5081f7` quick mouse edges | Keep | Upstream can overwrite press with release before the next display tick. Keep queued edges and native-event regression coverage. |
| `36c9649` deferred quit | Keep | Upstream has immediate native exit. Daymark needs application approval to finish durable saves before closing; generic cleanup still handles accepted exit. |
| `2bf89e0` nonbreaking references | Keep | Upstream segment wrapping does not preserve glue across style/font boundaries. Keep NBSP, narrow NBSP and word-joiner grouping and incremental-edit metadata. |

## v0.8.0 integration changes

The text layout conflict combines line alignment with explicit selection paint.
`ShapedTextLayoutStyled` retains upstream's literal transparent-zero semantics;
`ShapedTextLayoutStyledAligned` permits both capabilities together. Stock text
inputs keep direction-aware default alignment. Per-line span filtering remains
inside the common implementation, including the explicit-color path.

A new selection/alignment regression test exposed a carried-forward bug:
centered/end-aligned glyphs moved while selection/decorations stayed at the line
origin. `emitTextRuns` now shares the horizontal glyph offset with paint bands.
The test covers single/multiple lines, all explicit alignments and transparent
selection. Light and dark captures of these aligned selections were inspected. It failed before the fix and passes afterward.

Daymark publishes precomputed light/dark `CurrentColorScheme` values derived
from its own semantic palette. This replaces the removed `ButtonAccent` global;
app-owned button rendering reads `T().ButtonAccent`. Menus, fields, modal text
and scrim follow the app's appearance. Its module requirement is v0.8.0 with
the existing sibling replacement. Framework stock controls use upstream's new
focus-indicator semantics; editor carets continue to depend on keyboard focus.

## Verification environment and controls

Host: Apple M4 Pro, macOS/arm64. Compiled framework and Daymark benchmark binaries report Go 1.27.2.
All before/after binaries use the same toolchain. Tests use isolated temporary configuration and fixture
data. Baseline framework source was exported from the backup branch. Untouched
v0.8.0 source was exported from `upstream/master`. Temporary workspaces include
all separately versioned framework examples/extensions so they consume these
local sources rather than an installed module.

Full functional suites, targeted race checks, platform builds, snapshot
attribution and measurements are recorded below. Snapshot goldens are unchanged.

### Snapshot attribution

The root framework suite reports eight controls-showcase and six widget snapshot
mismatches. All six widget actuals are byte-identical to untouched v0.8.0 on this
host. All eight showcase actuals are byte-identical to that control when only
nearest-face resolution is disabled through a Go source overlay. Light and dark
showcases were inspected: the retained patch selects the requested bold face
instead of falling back to regular weight.

All nested modules were also tested with the local source. Both fork and pristine
upstream produce snapshot failures on this host. Of 108 comparable actual PNGs,
48 match byte-for-byte and 60 differ with the normal fork. With only nearest-face
resolution disabled, all 94 comparable nested-example PNGs match byte-for-byte
(eight showcase and six widget PNGs are covered separately). Haystack's grouped
search drive test also fails on both fork and untouched upstream. These are
attributed control failures, not blanket exemptions for later changes.

Daymark's main workspace, task dialog, split Markdown editor/viewer and Ask
answer were rendered and inspected in both appearances. Existing scroll,
selection/copy, status-reference, table/cursor and shortcut regressions exercise
interaction beyond the static captures.

### Race-test baseline

The broad framework race run fails on unsynchronized test access to the shared
file caches and on a UDP listener surviving into the following input test.
The original fork reproduces these same race locations. The broad Daymark root
race run exposes status/projection timer callbacks outliving tests and racing
with subsequent global-state changes; the original app/fork reproduces them.
The full viewer race suite exceeds architecture-render timeout/goroutine-settle
limits on both framework revisions. These failures predate this upgrade.

Isolated retained-patch race tests, Cocoa/app race checks, editor race tests,
Daymark appearance/typography/tab/Ask selection/quit checks and Android bridge
race checks pass. The full normal suites exercise the diagram cases without
race-detector instrumentation. No full-suite race-clean claim is made.

### Reproduction

Run from the fork (root and separately versioned modules are distinct):

```sh
go test ./...
go test ./... -skip '^TestSnapshot'
go test -race . -run '^Test(Resolved|Flatten|Shape|Large|Bidi|Calculate|FontEpoch|Nonbreaking|UseOpaque|Blit|LoadImageDoesNot|LookupClosest|SystemFontParser|Quit|FocusReveal|RevealDelta|ControlFocus)'
go test -race ./cocoabackend ./app
go test . -run '^$' -bench 'BenchmarkBlit.*Diagram' -benchmem
```

To test nested modules against this fork, create a temporary `go.work` containing
the root and every directory with a `go.mod`, set `GOWORK` to it, and run
`go test ./...` from each module. An ordinary root `go test ./...` excludes these
nested modules as of v0.8.0.

Run from Daymark:

```sh
go test ./...
go test -race . -run '^Test(SyncTheme|Theme|Typography|WorkspaceTabShortcut|Quit|CmdQ|Hindsight.*(Scroll|Selection|Copy))'
go test -race ./internal/markdowneditor
go test ./internal/markdowneditor -run '^$' -bench '^BenchmarkMarkdownLargeFileFrame$' -benchmem -benchtime=20x
go test ./internal/markdownviewer -run '^$' -bench '^Benchmark(ViewerLargeDocumentFrame|ViewerLargeSingleFenceFrame|ArchitectureExpandedModalScrollPaint)$' -benchmem -benchtime=100x
go test . -run '^$' -bench '^BenchmarkDaymarkFixtureFrame$' -benchmem -benchtime=100x
make build build-darwin build-windows
python3 scripts/check-docs.py --workspace
```

Run `sh scripts/test.sh` from Android for bridge race checks, Kotlin unit tests,
lint and debug APK assembly. Native Android UI was not changed; device tests
and backend integration scenarios were not part of this framework upgrade.

### Performance

Four pairs of runs alternate after/before and before/after order, with no
competing test/build jobs during timing. Medians below use 20 iterations for
each large-editor scenario, 100 for whole-app/viewer/modal scenarios and
100 ms for direct blits. The viewer control waits for the asynchronous system
font scan via an identical temporary benchmark overlay on both revisions.
The whole-app fixture benchmark includes theme publication and app chrome.

| Scenario | Before | v0.8.0 fork | Change |
| --- | ---: | ---: | ---: |
| Editor steady | 7.000 ms | 6.696 ms | -4.3% |
| Editor scroll | 6.344 ms | 6.236 ms | -1.7% |
| Editor equal-length overwrite | 18.618 ms | 19.062 ms | +2.4% |
| Editor insertion | 177.916 ms | 176.888 ms | -0.6% |
| Whole-app fixture (light) | 0.172 ms | 0.168 ms | -2.5% |
| Whole-app fixture (dark) | 0.162 ms | 0.158 ms | -2.3% |
| Opaque diagram blit | 0.146 ms | 0.152 ms | +3.7% |
| Rounded opaque diagram blit | 0.196 ms | 0.201 ms | +2.5% |
| Viewer steady (400 sections) | 0.208 ms | 0.216 ms | +3.5% |
| Viewer scroll (400 sections) | 1.091 ms | 1.126 ms | +3.2% |
| Large code fence steady | 1.398 ms | 1.307 ms | -6.5% |
| Large code fence scroll | 1.354 ms | 1.292 ms | -4.6% |
| Expanded diagram scroll + software paint | 4.646 ms | 4.695 ms | +1.1% |

There is no material slowdown across the tested scenarios. Small timing
differences reverse between runs; the initial single-order run showed a 15%
steady-editor increase that did not reproduce in the alternating measurements.
Large-editor allocations are unchanged: about 32.04 MB/steady frame, 66.55 MB
per overwrite and 305.11 MB per insertion. Overwrites still shape one segment.
The rounded opaque blit remains approximately 0.20 ms versus 3.14 ms for the
general path. Insertions still exceed an interactive frame budget; the upgrade
does not claim to solve that existing limitation. Native compositor FPS and
end-to-end presentation latency were not measured.

### Final checks

- Daymark `go test ./...`: passes, including the new stock-scheme switch test.
- Framework `go test ./...`: functional checks pass; only the 14 attributed
  root snapshot cases fail (eight controls + six widgets).
- Framework `go test ./... -skip '^TestSnapshot'`: passes, including native
  controls/theme drive tests. Final root/widgets/Cocoa/app checks also pass.
- All 18 separately versioned modules tested against the local fork compile.
  Seven suites pass; eleven retain snapshot failures. Those failures and the
  Haystack grouped-search drive failure reproduce in pristine v0.8.0 controls;
  all extensions and separately versioned demos pass.
- Targeted race checks for retained patches, Cocoa/app, Daymark appearance,
  typography, tab shortcuts, Ask selection and quit: pass. Editor race suite
  and Android bridge race suite pass. Broad baseline races/timeouts are listed
  above rather than hidden by the focused runs.
- Android `sh scripts/test.sh`: passes (bridge race, Kotlin tests, lint, debug APK).
- Daymark Linux/amd64, macOS/arm64 and Windows/amd64 builds: pass.
- Documentation check: 115 Markdown documents across three repositories,
  zero errors. Changed Go files formatted; Git whitespace checks pass.

Local release builds still replace Shirei with the sibling checkout. The
release workflow clones the published fork master, which has not been updated;
publishing requires coordinating these local framework and app commits.

---

# Historical v0.7.0 patch audit

Status: Historical audit of the revisions below. Branch, publication, test counts,
and benchmark results describe that audit; inspect current Git state and rerun
applicable checks for a new change.

Updated 2026-09-19 from `364660b` (v0.6.0) plus the local patch stack through
`8f7ea06` to upstream `53ac833` (latest upstream master, v0.7.0).
The original checkout is preserved on `master`; the updated checkout is on
`upgrade/shirei-v0.7.0`. Nothing has been pushed.

## Original patches

| Original commit | Decision | Reason |
| --- | --- | --- |
| `f086d82` resolved-style scans | Keep partly | Upstream now builds style runs linearly. Retain binary lookup for paint and the coalescing behavior tested by the fork. |
| `20b821d` boundary-event span flattening | Keep | Upstream still scans all spans at each breakpoint. |
| `a35b314` per-pass shaping lookups | Keep partly | Upstream interns/caches font-family resolution. Retain forward span traversal and per-rune glyph/face memoization using interned family IDs. |
| `631fd02` segment shaping cache | Keep | Upstream caches whole paragraphs, not reusable segments across edits. Include the new primary-metrics font in segment keys. |
| `bee5818` bounded large-document cache | Keep and adapt | Both wrapped and upstream's new unwrapped large-document caches are capped at two entries; segment cache stays bounded at 524,288 entries. |
| `90f1f7c` incremental equal-length edits | Keep and adapt | Refresh paint geometry only for changed lines, preserve immutable data for unchanged lines, and invalidate on font-registry changes. Conservative fast path permits same-script ASCII letter/digit overwrites; other edits take the complete path. |
| `22fe2d7` per-line bidi cache | Keep | Paragraph cache hits do not help after an edit. Keep 65,536 cached lines; do not restore the old separate whole-document bidi cache. |
| `5fb76e2` resolved-span shaping | Keep public API | Upstream has an internal flattened-span path; expose the fork's resolved-span entry points through it. |
| `68df1f2` viewport text layout | Keep and adapt | Upstream does not virtualize this app-owned editor. Match upstream's symmetric ink padding and expose full layout height/padding for the app. |
| `c266e4b` asynchronous image reads | Keep | File reads and pixel decoding must stay outside the frame lock. |
| `e5fdeb7` skip unused decorations | Keep partly | Apply the checks to upstream's compact paint bands, not the removed per-glyph container implementation. |
| `82653b3` nearest font face | Keep partly | Retain nearest stretch/style/weight matching and its cache under upstream's registry lock. Upstream already memoizes parser failures and provides a richer fallback system; preserve those implementations. |
| `2be8390` shaped line leading | Drop | Upstream includes leading in the line's minimum height. |
| `a9b4468` opaque image blits | Keep partly | Drop ARM RGBA/BGRA assembly and old per-frame conversion. Upstream caches channel ordering and copies opaque rectangular rows. Retain the caller opacity hint and rounded-clip interior row copies using already ordered pixels. |
| `a9ca24b` Cocoa termination hook | Drop | Upstream calls generic exit cleanup for native termination and `app.Quit`. Daymark registers its cleanup with `generic.AddExitCleanup` on every platform. |
| `8f7ea06` asynchronous decoding of small images | Keep | Compressed size does not bound decode cost. Keep synchronous completed pixels only for headless snapshots. |

## Integration fixes

Limit paint/color-cache hashing to spans intersecting each line. Without this,
upstream's new glyph-color cache scanned the entire large document for every
visible line and steady frames regressed to approximately 91 ms. The corrected
path takes approximately 6 ms.

The accompanying Daymark changes use interned font styles, `IconGlyph`, upstream
exit cleanup and focus navigation. Its custom segmented controls remain app-owned.
Translated editor glyph blocks have explicit full-content bounds and no inner
clip; their viewport still clips them. Selection uses a stable outer container
when upstream switches between single-line and selected-text layout structures.

## September 30, 2026: focus reveal for oversized content

Focus reveal preserves the current scroll offset on an axis when a focus target
is at least as large as the scroll port and intersects its content clip. This
prevents clicking a long Daymark Ask Hindsight answer from snapping its top into
view and changing the text under a selection drag. Small controls and entirely
off-screen targets retain the existing reveal behavior. Framework regression
coverage checks visible and off-screen bounds; the desktop regression exercises
scrolling, selection and copy through the Ask answer card in both themes.

Validated on macOS/arm64 with Go 1.27.0: desktop and Android bridge suites pass;
the framework suite passes except for 13 snapshot mismatches. Each mismatch
reproduces with byte-identical PNGs using an overlay of the unchanged framework
source. Light and dark selected-answer captures were inspected.

## October 1, 2026: Control-Tab delivery and shortcut focus

The Cocoa view now handles Ctrl+Tab and Ctrl+Shift+Tab in
`performKeyEquivalent:` and forwards them to the normal key-down path. AppKit
can otherwise consume these keys in its native key-view loop before `keyDown:`
reaches Shirei. Other key equivalents continue through the superclass.

Shirei's own control-focus ring also runs only for plain Tab and Shift+Tab.
Modified Tab shortcuts reach the application without scheduling a focus change
before its frame builder can consume the key.

Cocoa retains the modifier flags from the pending `keyDown` while delivering
that key to the application frame. Previously a `flagsChanged` release before
the display tick replaced Ctrl+Tab or Ctrl+Shift+Tab with plain Tab. The frame
temporarily uses the captured key modifiers, then restores the live held-key
state; this does not change the backend's existing single pending-key policy.

Regression coverage constructs native NSEvents and dispatches them through the
registered view's `performKeyEquivalent:` selector, then delivers the frame
after modifier release. Both shortcuts fail with the previous AppKit source
and pass with the override. Separate tests cover key down/up modifier retention,
unhandled key equivalents, and control-focus preservation when the application
consumes modified Tab. Plain Tab and Shift+Tab retain their existing behavior.

`go test ./cocoabackend`, `go test -race ./cocoabackend`, and all 1,889 Daymark
desktop tests pass. The full framework suite has 13 snapshot differences;
their actual images are byte-identical with all three keyboard changes removed
through a source overlay. The native-selector tests do not open a window;
end-to-end verification in the user's `go run .` window remains outstanding.

## Validation of the September 19 upgrade

- Daymark: `go test ./...` passes, 1,701 tests across 36 packages.
- Daymark: `make build build-darwin build-windows` succeeds for Linux/amd64,
  macOS/arm64 and Windows/amd64.
- Light and dark headless previews rendered and visually inspected.
- Fork: 502 tests pass, 10 skip, and 13 snapshot comparisons fail. An untouched
  upstream `53ac833` checkout has the same 13 failures on this macOS host.
  Eleven actual PNGs are byte-identical to that control. The two piano images
  retain the fork's nearest-weight font behavior (bold key labels); both versions
  were inspected. Snapshot baselines were not rewritten.
- Regression tests verify one-segment edits, equality with full layout/paint
  geometry, unchanged-line sharing, font-epoch invalidation, image blending,
  viewport height, long-field horizontal scrolling, caret alignment and selection.

## Performance

Apple M4 Pro, Go 1.27.0, macOS/arm64. Same 621,581-byte Markdown fixture;
five iterations per scenario, three repetitions; medians below. Updated
benchmarks wait for the new asynchronous system-font scan to finish, matching
the old fork's synchronous startup. These are headless frame-production timings,
not native GPU FPS measurements.

| Scenario | Original fork | Updated fork |
| --- | ---: | ---: |
| Steady frame | 8.25 ms | 5.95 ms |
| Scrolling frame | 8.24 ms | 5.38 ms |
| Equal-length visible edit | 26.20 ms | 19.05 ms |
| Length-changing insertion | 197.74 ms | 156.93 ms |
| Segments shaped per visible overwrite | 1 | 1 |

Steady-frame allocation drops from 37.95 MB to 32.04 MB. Insertion allocation
increases from 255.65 MB to about 295.82 MB because the updated pipeline retains
additional unwrapped and paint geometry; both large-document caches remain
bounded. Arbitrary insertion still exceeds a 16.7 ms frame budget.

For 1600×1000 opaque images, direct painting remains around 0.15–0.16 ms.
The retained rounded-clip path takes about 0.21 ms versus 3.21 ms through the
general blend path. The new renderer expects preordered pixels, so these direct
blit measurements exclude upstream's one-time channel conversion.

Reproduce from Daymark:

```sh
go test ./internal/markdowneditor -run '^$' \
  -bench '^BenchmarkMarkdownLargeFileFrame$' -benchmem -benchtime=5x -count=3
```

Reproduce from this fork:

```sh
go test . -run '^$' -bench 'BenchmarkBlit.*Diagram' \
  -benchmem -benchtime=100ms -count=3
```

Daymark's release workflow still clones the published fork's `master`. Publishing
this local update requires coordinating the fork and app changes; the local
build uses the updated sibling checkout through its existing module replacement.

## October 1, 2026: nonbreaking status references

Nonbreaking spaces, narrow nonbreaking spaces and word joiners preserve their
no-break boundary across font and style segments. Wrapping fits each glued
group as a unit, so a Daymark task status icon cannot stay on the previous line
when its first label word wraps. Hard newlines retain their existing behavior;
ordinary segment wrapping is unchanged. The scan is linear and adds no paragraph
buffer. Incremental ASCII edits retain the segment's glue metadata.

Desktop regression coverage checks equal icon slots, shared baselines, wrapping,
click targets and copying authored text without generated status decorations.
The framework regression fails with the unchanged source and passes with this
patch. Desktop package tests, focused race checks and Android bridge race tests
pass. All 13 framework snapshot mismatches reproduce with byte-identical actual
PNGs under an unchanged-source overlay; snapshot baselines were left intact.

## October 2, 2026: Cocoa quick-click edge delivery

The Cocoa backend queues mouse button edges and delivers one edge per frame.
AppKit can report both mouse-down and mouse-up for a trackpad tap before the
display tick; storing a single transient action allowed the release to replace
the press, so `PressAction` never completed. Ordered delivery makes tap-to-click
and physical clicks equivalent for primary and secondary buttons while leaving
macOS responsible for gesture recognition.

Regression coverage submits down and up without an intervening frame, verifies
primary and secondary edge order, completes one ordinary `PressAction`, and
checks that single edges do not repeat. On macOS/arm64 with Go 1.27.0, the Cocoa
package and race suites pass, as do all 1,946 Daymark desktop tests. A native
window smoke verifies primary click, secondary click, and drag-release. The full
framework run retains 13 pre-existing snapshot mismatches; its unrelated Metal
glyph-clip test also reproduces a Go runtime “pointer to free object” failure
when run alone.

## October 3, 2026: deferred application quit

`SetQuitHandler` lets Daymark retain the window while its shared object store
flushes memory-only edits. Native Cocoa close/menu termination, X11 close,
Wayland close and client decoration, Win32 close, and `app.Quit` delegate requests
without stopping the event loop. Applications without a handler retain upstream
exit cleanup. The application owns saving, conflict recovery and final exit.

Verification is recorded in [Daymark's shared-object verification report](../daymark-ui/docs/application-state-verification.md). The
existing rendering/text patch stack and snapshot baselines remain unchanged.

## Peer document windows

Daymark uses activating, non-floating TopLevel popups for secondary Page
windows. Their lifetime is anchored to the main window so closing the window
that initiated extraction leaves the new peer open. Cocoa uses an NSWindow
with ordinary document chrome. X11 omits the transient-for property. The
optional OnCloseRequest hook runs in the native popup's UI context before a
user close. Programmatic closure remains unconditional. Popup focus and title
operations run on the UI thread, with activation subject to desktop policy.

Run `go test ./...` here and `go test -race . -run 'TestSecondary|TestWindowTransfer'`
in the sibling desktop checkout to exercise the native hook and application
lifecycle.

## Linux primary selection

X11 and Wayland publish settled text selections independently of explicit clipboard
commands. The Wayland backend uses the optional primary selection v1 protocol.
PRIMARY paste has its own transient frame input so modal editors can distinguish
it from commands and IME commits. Run the backend tests on Linux. Set
`SHIREI_TEST_X_DISPLAY` to a disposable X server to exercise selection ownership.

## Trackpad pinch

`FrameInputData.Magnify` holds how much a pinch grew during a frame, from AppKit's
`magnifyWithEvent:`. It is separate from Ctrl+scroll, so a pinch does not scroll views
that ignore it. Other backends leave it at zero. Daymark's diagram viewer and LLM Chat's
image popup use it, so publish this before a release that includes them. Run
`go test -run TestPinch ./cocoabackend`.
