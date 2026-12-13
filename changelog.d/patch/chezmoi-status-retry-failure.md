- When `chezmoi status` failed in a way no single file reproduced, `resolve`
  and `setup` took every dotfile chezmoi could not report on as matching the
  state repo: they recorded it as synced, left a pending script unrun, and
  reported nothing. They now report each such file as failed and leave it out
  of the sync record, and run each such script as pending, as they already
  did for a file or script chezmoi failed on alone.
