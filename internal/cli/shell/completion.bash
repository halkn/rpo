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
    # Names come from the services too, so one that would end the quote or be
    # expanded in it is left out.
    case $quote in
      \") [[ $word == *[\"\$\`\\!]* ]] && continue ;;
      \') [[ $word == *\'* ]] && continue ;;
      *) printf -v word %q "$word" ;;
    esac
    COMPREPLY+=("$word")
  done < <(command rpo __complete "${COMP_WORDS[@]:1:COMP_CWORD-1}" "$cur" 2>/dev/null)
}
complete -F _rpo rpo
