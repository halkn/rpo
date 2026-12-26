_rpo() {
  local cur=${COMP_WORDS[COMP_CWORD]} quote= word
  # The word is as typed. Inside an open quote a candidate is inserted as it is;
  # otherwise it needs escapes, which have to come off again here.
  case $cur in
    [\"\']*) quote=${cur:0:1} cur=${cur:1} ;;
    *) cur=${cur//\\/} ;;
  esac
  COMPREPLY=()
  while IFS= read -r word; do
    [[ -n $quote ]] || printf -v word %q "$word"
    COMPREPLY+=("$word")
  done < <(command rpo __complete "${COMP_WORDS[@]:1:COMP_CWORD-1}" "$cur" 2>/dev/null)
}
complete -F _rpo rpo
