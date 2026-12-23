# Written by macelium, which rewrites it when it changes. ~/.bashrc.local and the
# login file's .local file load it.
# At a terminal's first prompt it prints the line macelium's last drift check
# left, and starts a check in the background when the next one is overdue. With
# neither to do, it starts no program, but for date before bash 4.2.
if [[ $- == *i* && ${BASH##*/} != sh && -z ${_macelium_drift-} ]]; then
  _macelium_drift=1
  # Not exported, so that a shell started from this one prints too.
  export -n _macelium_drift

  _macelium_drift_prompt() {
    local status=$?
    if [[ $_macelium_drift == 1 ]]; then
      _macelium_drift=2
      PROMPT_COMMAND=${PROMPT_COMMAND#_macelium_drift_prompt$'\n'}
      _macelium_drift_run
    fi
    return "$status"
  }

  _macelium_drift_run() {
    local macelium=~/.local/bin/macelium check=~/.local/state/macelium/drift-check log=~/.local/state/macelium/logs/drift.log
    local overdue='' line='' now=''
    [[ -x $macelium ]] || return 0
    if [[ -r $check ]]; then
      { IFS= read -r overdue; IFS= read -r line; } <"$check"
    fi
    if [[ $overdue =~ ^[1-9][0-9]+$ ]]; then
      [[ -z $line ]] || printf '%s\n' "$line"
      if ((BASH_VERSINFO[0] * 100 + BASH_VERSINFO[1] >= 402)); then
        printf -v now '%(%s)T' -1
      else
        now=$(date +%s)
      fi
      ((now >= overdue)) || return 0
    fi
    [[ -w ${log%/*} ]] || log=/dev/null
    # Away from the terminal, where git or ssh would ask for a password.
    local detach=''
    ! type -P setsid >/dev/null || detach=setsid
    ($detach "$macelium" scheduled-check </dev/null >>"$log" 2>&1 &)
  }

  # First, so that what is there keeps the status it reads. Some systems make it
  # read-only.
  { PROMPT_COMMAND=_macelium_drift_prompt$'\n'${PROMPT_COMMAND-}; } 2>/dev/null
fi
