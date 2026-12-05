That pruning only fires if the write lands under the right name, so write **one
`.d2` per tool call, named by absolute `Path`** under
`${AEYE_DIR:-/tmp/claude-status}/images/diagrams/src/<name>.d2`. The hook reads
the `Path` of `write_file` and `edit_file` calls, resolved against the
*project* `cwd`; a `.d2` created by `run_command` (heredoc, `sed -i`) is not
picked up — use `write_file` or `edit_file`.
