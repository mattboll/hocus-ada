#!/bin/sh
# A door written in shell: it says it is ready, waits for hello, then relays one message.
echo '{"type":"ready"}'
read -r hello
case "$hello" in *'"type":"hello"'*) ;; *) echo '{"type":"log","text":"no hello"}'; exit 1;; esac
echo 'not json'
echo '{"type":"message","thread":"Bad Name","text":"dropped"}'
echo '{"type":"message","thread":"general","when":"2026-05-04T09:00:00+02:00","text":"Hello","reply_to":"p-1"}'
echo '{"type":"teleport"}'
