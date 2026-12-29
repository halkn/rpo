#compdef rpo
_rpo() {
  local quote=$compstate[quote] cur
  local -a before names
  # The words are as typed. PREFIX leaves out the quote it is in, which decides
  # what a backslash means.
  cur=${(Q)${:-$quote$PREFIX$quote}}
  (( CURRENT > 2 )) && before=("${(@Q)words[2,CURRENT-1]}")
  names=(${(f)"$(command rpo __complete "${before[@]}" "$cur" 2>/dev/null)"})
  # rpo has already chosen between the cases; compadd must not drop its choice.
  compadd -M 'm:{a-zA-Z}={A-Za-z}' -a names
}
# From a file in $fpath, the first call runs this file in place of _rpo.
if [[ $funcstack[1] == _rpo ]]; then
  _rpo "$@"
else
  compdef _rpo rpo
fi
