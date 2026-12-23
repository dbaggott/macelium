- Say that a file or script is for macOS or Linux only, for all your machines:
  `macelium config catalog os <path> macos|linux|both`, or a choice in
  `macelium resolve` once your state repo is used with Linux. The other
  machines leave it alone, and a copy already there stays.
- Share lines for one OS: `~/.zprofile.macos` is written on Macs only and
  `~/.zprofile.linux` on Linux only, and so for every file with a `.local` one.
  The first use of these or of the marks above raises the state repo's contract
  to 4, which every machine then needs this version for.
- Lines that look like they're for the other system can be made to take effect
  there alone. In a shell's startup file, `macelium resolve` offers to wrap them
  in a check of the system, where they are. In `~/.gitconfig`, it offers to move
  them to `~/.gitconfig.macos` or `~/.gitconfig.linux`, when that can't change
  which setting wins.
- Lines already under a check of the system, and comments, are no longer pointed
  out as being for the other one in a shell's startup file, nor comments in
  `~/.gitconfig`.
