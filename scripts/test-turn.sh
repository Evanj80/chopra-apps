#!/bin/sh
# Synthetic in-container loopback test only. No ports, network, production secrets or logs.
set -eu
cd "$(dirname "$0")/.."
image=coturn/coturn@sha256:ccdbc51e6f072130b0fc9eebda21f8d026d0a25581746c52557e887818011a3f
docker run --rm --network none --cap-drop ALL --cap-add NET_BIND_SERVICE --security-opt no-new-privileges \
  --read-only --tmpfs /tmp:rw,nosuid,nodev,size=16m \
  -v "$PWD/deploy/turn/turnserver.conf.example:/example.conf:ro" \
  --entrypoint sh "$image" -ec '
    # Turnutils must be able to exchange packets on loopback in this isolated test.
    sed "/^denied-peer-ip=127/d" /example.conf > /tmp/test.conf
    testkey=$(head -c 32 /dev/urandom | base64)
    echo "static-auth-secret=$testkey" >> /tmp/test.conf
    turnserver -c /tmp/test.conf --allow-loopback-peers --allowed-peer-ip=127.0.0.1 --listening-ip=127.0.0.1 --relay-ip=127.0.0.1 &
    pid=$!
    sleep 1
    kill -0 "$pid"
    timeout 20 turnutils_uclient -y -c -n 4 -m 1 -W "$testkey" -p 3478 127.0.0.1 > /tmp/result 2>&1 || { tail -8 /tmp/result; exit 1; }
    tail -6 /tmp/result
    grep -Eq "tot_recv_msgs=[1-9]" /tmp/result
    grep -Eq "Total lost packets 0|tot_lost_pkts=0" /tmp/result
  '
