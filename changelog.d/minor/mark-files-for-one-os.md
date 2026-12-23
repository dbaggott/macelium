- Say that a file or script is for macOS or Linux only, for all your machines:
  `macelium config catalog os <path> macos|linux|both`, or a choice in
  `macelium resolve` once your state repo is used with Linux. The other
  machines leave it alone, and a copy already there stays.
- Share lines for one OS: `~/.zprofile.macos` is written on Macs only and
  `~/.zprofile.linux` on Linux only, and so for every file with a `.local` one.
  `macelium resolve` offers to move such lines there. The first use of either
  raises the state repo's contract to 4, which every machine then needs this
  version for.
