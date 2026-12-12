## Gaps

Step 1 (ABC-799, drawings and derived files):
* `app.icns` -> no run: claim 2, the largest images rendered from the SVG, not enlarged, only has its read-back sizes recorded. A change that enlarges the small drawing passes.
* `app.ico` -> no run: claim 1, the 16, 20 and 24 px images from the small drawing, only has a contact sheet. A change that scales the large drawing down passes.

Step 2 (ABC-800, `window_windows.go`):
* `setSmallIcon` -> no run: it only compiles. A change that never sends `WM_SETICON` passes.
* `IconId: iconID` on the real window -> no run: the probe loads id 1 from the exe, not the id the window passes. A change that drops `IconId` passes.

Step 3 (ABC-801, `mac_install.py`):
* Icon copy before the old app is replaced (claim 3) -> run `test/test_tray_mac_install.py`: claim 3, the copy before the replace, has no test of the order. A change that copies after `bundle.replace` passes.

Branch:
* `tray/page.html` -> no run: the owner-asked header icon has no step and no test. A page without the icon passes.

Owner checks (planned): the small-icon drawing, the taskbar and Alt-Tab source, the Dock and Finder look.

## Covered

* Step 1: claims 1, 2 and 5 by the recorded probes and the `git check-attr` lines.
* Step 2: claims 1 to 3 by the associated-icon and `LoadImageW` probes and `go test ./tray`.
* Step 3: claims 1 and 2 by `test/test_tray_mac_install.py` (6 passed).

## Net

net: +0 -0 = 0 (budget 0 to 1)

## Probe only

* probe only: the exe's icon is the app's.
* probe only: icon group id 1 loads in the exe.

## Not checked

* not checked: the PNGs; only the progress log was read.
* not checked: the Go tests; none was rerun.
