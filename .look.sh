git config --global --add safe.directory '*'
PORT=8099 CGO_ENABLED=0 GOFLAGS=-buildvcs=false node /work/scripts/ui-preview.mjs > /tmp/preview.log 2>&1 &
pid=$!
timeout 240 sh -c 'until grep -qiE "listening on|ready|http://" /tmp/preview.log; do sleep 1; done'
cat /tmp/preview.log
node /work/.look.cjs
kill $pid
