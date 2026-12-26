_rpo() {
  local cur=${COMP_WORDS[COMP_CWORD]} word
  # The word is as typed, so the escapes added below have to come off again.
  cur=${cur//\\/}
  COMPREPLY=()
  while IFS= read -r word; do
    printf -v word %q "$word"
    COMPREPLY+=("$word")
  done < <(command rpo __complete "${COMP_WORDS[@]:1:COMP_CWORD-1}" "$cur" 2>/dev/null)
}
complete -F _rpo rpo
