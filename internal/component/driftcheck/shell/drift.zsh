# Written by macelium, which rewrites it when it changes. ~/.zshrc.local loads it.
# At a terminal's first prompt it prints the line macelium's last drift check
# left, and starts a check in the background when the next one is overdue. With
# neither to do, it starts no program.
if [[ -o interactive && -z ${_macelium_drift-} ]]; then
  # Not exported, so that a shell started from this one prints too.
  typeset -g +x _macelium_drift=1

  _macelium_drift_prompt() {
    emulate -L zsh
    precmd_functions=(${precmd_functions:#_macelium_drift_prompt})
    if [[ -t 1 ]]; then
      _macelium_drift_run
    elif autoload -Uz add-zle-hook-widget 2>/dev/null; then
      # Powerlevel10k's instant prompt holds the output back until its own first
      # prompt is drawn, and warns of any it held.
      zle -N _macelium_drift_line_init
      add-zle-hook-widget line-init _macelium_drift_line_init
    fi
  }

  _macelium_drift_line_init() {
    emulate -L zsh
    add-zle-hook-widget -d line-init _macelium_drift_line_init
    zle -I
    _macelium_drift_run
  }

  _macelium_drift_run() {
    emulate -L zsh
    local macelium=~/.local/bin/macelium check=~/.local/state/macelium/drift-check log=~/.local/state/macelium/logs/drift.log
    local overdue= line= now=
    [[ -x $macelium ]] || return 0
    if [[ -r $check ]]; then
      { IFS= read -r overdue; IFS= read -r line } <$check
    fi
    if [[ $overdue == [1-9]<-> ]]; then
      [[ -z $line ]] || print -r -- $line
      if zmodload zsh/datetime 2>/dev/null; then now=$EPOCHSECONDS; else now=$(date +%s); fi
      (( now >= overdue )) || return 0
    fi
    [[ -w ${log:h} ]] || log=/dev/null
    # Away from the terminal, where git or ssh would ask for a password.
    local detach=
    (( ! $+commands[setsid] )) || detach=setsid
    ( $detach $macelium scheduled-check </dev/null >>$log 2>&1 & )
  }

  typeset -ga precmd_functions
  precmd_functions+=(_macelium_drift_prompt)
fi
