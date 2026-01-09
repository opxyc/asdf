import Gio from "gi://Gio";
import GLib from "gi://GLib";
import { Extension } from "resource:///org/gnome/shell/extensions/extension.js";

const TRACKER_XML = `
<node>
  <interface name="com.opxyc.asdf">
    <signal name="WindowChanged">
      <arg type="s" name="app_name"/>
      <arg type="s" name="title"/>
    </signal>
  </interface>
</node>`;

export default class WindowTrackerExtension extends Extension {
  enable() {
    this._dbusImpl = Gio.DBusExportedObject.wrapJSObject(TRACKER_XML, this);
    this._dbusImpl.export(Gio.DBus.session, "/com/opxyc/asdf");

    this._lastApp = "";
    this._lastTitle = "";

    // Poll every 1000ms. This is safer than signals for background tracking.
    this._timeoutId = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 1000, () => {
      this._checkFocus();
      return GLib.SOURCE_CONTINUE;
    });

    console.log("Window Tracker: Heartbeat started.");
  }

  _checkFocus() {
    let win = global.display.focus_window;
    if (!win) return;

    let appName = win.get_wm_class() || "Unknown";
    let title = win.get_title() || "No Title";

    // Only emit if the window actually changed
    if (appName !== this._lastApp || title !== this._lastTitle) {
      this._lastApp = appName;
      this._lastTitle = title;

      try {
        this._dbusImpl.emit_signal(
          "WindowChanged",
          GLib.Variant.new_tuple([
            GLib.Variant.new_string(appName),
            GLib.Variant.new_string(title),
          ])
        );
      } catch (e) {
        // Silently ignore if DBus isn't ready
      }
    }
  }

  disable() {
    if (this._timeoutId) {
      GLib.source_remove(this._timeoutId);
      this._timeoutId = null;
    }
    if (this._dbusImpl) {
      this._dbusImpl.unexport();
      this._dbusImpl = null;
    }
  }
}
