# rpo is a child process and cannot change the shell's directory, so this
# function does it for `rpo cd`. Everything else goes to the command as it is.
rpo() {
  if [[ ${1-} != cd ]]; then
    command rpo "$@"
    return
  fi
  local out
  out=$(command rpo "$@") || return
  if [[ -d $out ]]; then
    cd -- "$out"
  else
    # `rpo cd --help`
    printf '%s\n' "$out"
  fi
}
