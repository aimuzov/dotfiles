function srv.pick
    set -l subdir $argv[1]

    # Configs are what I go there for, and it keeps pickers off the remote root
    test -n "$subdir"; or set subdir etc

    set -l hosts (for config in ~/.ssh/config ~/.ssh/{av,git,projects,legacy}/config
        test -f "$config"; and string replace -rf '^\s*Host\s+' '' <"$config"
    end | string split ' ' | string match -v '*\**' | awk '!seen[$0]++')

    if test (count $hosts) -eq 0
        echo "srv.pick: no hosts in ~/.ssh/config" >&2
        return 1
    end

    set -l host (printf '%s\n' $hosts | fzf --prompt="SSH Hosts > " --height=~50% --layout=reverse --border --exit-0)

    if test -z "$host"
        echo "No host selected"
        return
    end

    srv.mount $host; or return 1

    set -l mount_point (srv.mountpoint $host)
    set -l target $mount_point/$subdir

    if not test -d $target
        echo "srv.pick: $subdir not found, opening the mount root" >&2
        set target $mount_point
    end

    # Passing the directory to nvim opens a tree instead of the dashboard,
    # and leaves cwd wherever the shell was, so pickers look at the wrong tree
    pushd $target
    nvim
    popd
end
