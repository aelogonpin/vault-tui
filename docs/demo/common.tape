# Shared settings. Run the tapes from the repo root with record.sh, which
# starts a throwaway dev Vault seeded with fake data.
Set Shell "bash"
Set FontSize 19
Set Width 1600
Set Height 900
Set Padding 24
Set Theme "Catppuccin Mocha"
Set TypingSpeed 55ms
Set WindowBar Colorful
Set BorderRadius 10
Hide
Type "export HOME=$PWD/.demo-home PATH=$PWD:$PATH VAULT_ADDR=http://127.0.0.1:18300 VAULT_AUTH_METHOD=token VAULT_TOKEN=root PS1='\[\e[1;35m\]❯ \[\e[0m\]' && mkdir -p $HOME && clear"
Enter
Sleep 500ms
Show
