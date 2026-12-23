# Written by macelium, which rewrites it when it changes.
# ~/.config/fish/conf.d/macelium.fish loads it.
# At a terminal's first prompt it prints the line macelium's last drift check
# left, and starts a check in the background when the next one is overdue. With
# neither to do, it starts no program, but for date before fish 3.6.
if status is-interactive; and not set -qg _macelium_drift
    # Not exported, so that a shell started from this one prints too.
    set -gu _macelium_drift 1

    function _macelium_drift_prompt --on-event fish_prompt
        functions -e _macelium_drift_prompt
        set -l macelium ~/.local/bin/macelium
        set -l check ~/.local/state/macelium/drift-check
        set -l log ~/.local/state/macelium/logs/drift.log
        set -l overdue
        set -l line
        test -x $macelium; or return 0
        if test -r $check
            begin
                read -l first
                read -l second
                set overdue $first
                set line $second
            end <$check
        end
        if string match -qr '^[1-9][0-9]+$' -- "$overdue"
            test -z "$line"; or printf '%s\n' "$line"
            set -l now
            set -l times
            if builtin -n | string match -q path
                # When the file was written, and how long ago that was.
                set times (path mtime -- $check 2>/dev/null) (path mtime -R -- $check 2>/dev/null)
            end
            if test (count $times) -eq 2
                set now (math $times[1] + $times[2])
            else
                set now (date +%s)
            end
            test "$now" -ge "$overdue"; or return 0
        end
        test -w ~/.local/state/macelium/logs; or set log /dev/null
        # Away from the terminal, where git or ssh would ask for a password.
        set -l run $macelium scheduled-check
        command -q setsid; and set -p run setsid
        $run </dev/null >>$log 2>&1 &
        disown $last_pid 2>/dev/null
    end
end
