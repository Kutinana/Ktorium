import subprocess
from pathlib import Path

app = Path(defines["app"])
files = [str(app)]
symlinks = {"Applications": "/Applications"}
icon = str(app / "Contents/Resources/Ktorium.icns")
filesystem = "APFS"
format = "UDZO"

# Finder measures icon centers from the top of the content area, below the title bar.
# dmgbuild combines background.png and background@2x.png into a single TIFF.
background = str(app.parent / "background.png")
window_rect = ((300, 240), (600, 340))
icon_size = 112
text_size = 13
icon_locations = {app.name: (158, 168), "Applications": (442, 168)}


def create_hook(mount_point, options):
    # Changes to Finder metadata on the copy (e.g. hiding .app) can invalidate its signature.
    subprocess.run(
        ["codesign", "--verify", "--deep", "--strict", Path(mount_point) / app.name],
        check=True,
    )
