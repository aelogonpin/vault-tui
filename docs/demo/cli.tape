Output docs/demo/out/cli.gif
Output docs/demo/out/cli.mp4
Source docs/demo/common.tape
Set Height 1000
Type "vault-tui approle setup --client acme --save-to acme/approle"
Sleep 400ms
Enter
Sleep 3s
Screenshot docs/demo/out/cli-setup.png
Type "clear"
Enter
Type "vault-tui kv ls acme/apps/web/"
Enter
Sleep 1.5s
Type "vault-tui kv put acme/apps/web/config LOG_LEVEL=warn --merge"
Enter
Sleep 1.5s
Type "vault-tui kv get acme/apps/web/config"
Enter
Sleep 2s
Type "vault-tui approle clients"
Enter
Sleep 2.5s
Screenshot docs/demo/out/cli-kv.png
