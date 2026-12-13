function vps-direct --description 'Прямой маршрут до серверов aleshavpnov мимо туннеля VPN'
    # Happ в режиме TUN забирает весь трафик, и выкат образа до мастера шёл через ноду
    # на ~230 КБ/с. Маршрут до конкретного хоста главнее маршрута по умолчанию, поэтому
    # серверам хватает host-маршрутов через шлюз физической сети. -d убирает их обратно.
    argparse d/delete -- $argv
    or return

    set -l ips (awk '$2 ~ /^avpnov-/ && $1 ~ /^[0-9A-Fa-f:.]+$/ { print $1 }' /etc/hosts | sort -u)
    if test (count $ips) -eq 0
        echo 'в /etc/hosts нет строк avpnov-*' >&2
        return 1
    end

    set -l result 0
    for family in inet inet6
        set -l addresses (string match -v '*:*' -- $ips)
        if test $family = inet6
            set addresses (string match '*:*' -- $ips)
        end
        test (count $addresses) -gt 0; or continue

        if set -q _flag_delete
            for ip in $addresses
                sudo route -n delete -$family -host $ip >/dev/null; or set result 1
            end
            continue
        end

        # Сохраняем зону IPv6-шлюза (например, fe80::1%en0).
        set -l gw (netstat -rn -f $family | awk '$1 == "default" && $4 !~ /^(utun|bridge)/ && $2 ~ /[.:]/ { print $2; exit }')
        if test -z "$gw"
            echo "не нашёл шлюз физической сети ($family), пропускаю $addresses" >&2
            set result 1
            continue
        end

        for ip in $addresses
            sudo route -n delete -$family -host $ip >/dev/null 2>&1
            sudo route -n add -$family -host $ip $gw >/dev/null; or return 1
        end
        echo "через $gw: $addresses"
    end
    return $result
end
