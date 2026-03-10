Shell extension is required to collect the required window events. This is a backup and not in use currently.

Install it using:

```bash
cp -rf asdf@opxyc ~/.local/share/gnome-shell/extensions/
```

And run:

```bash
gnome-extensions enable asdf@opxyc
```

Give permission to listen to events:

```sh
sudo usermod -aG input $USER 
```

Now, relogin for the change to take effect.

You can verify the extension is emitting signals with:

```sh
dbus-monitor --session "type='signal',interface='com.opxyc.asdf'"
```
