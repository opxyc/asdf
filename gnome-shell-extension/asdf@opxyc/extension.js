import Gio from "gi://Gio";
import GLib from "gi://GLib";
import { Extension } from "resource:///org/gnome/shell/extensions/extension.js";

const TRACKER_XML = `
<node>
  <interface name="com.opxyc.asdf">
    <signal name="ActivityChanged">
      <arg type="s" name="app_name"/>
      <arg type="s" name="title"/>
      <arg type="u" name="idle_ms"/>
    </signal>
  </interface>
</node>`;

export default class WindowTrackerExtension extends Extension {
  enable() {
    this._dbusImpl = Gio.DBusExportedObject.wrapJSObject(TRACKER_XML, this);
    this._dbusImpl.export(Gio.DBus.session, "/com/opxyc/asdf");

    this._idleMonitor = global.backend.get_core_idle_monitor();

    // Emit unconditionally every second — acts as daemon heartbeat.
    this._timeoutId = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 1000, () => {
      this._checkFocus();
      return GLib.SOURCE_CONTINUE;
    });

    console.log("[asdf] Activity tracker started.");
  }

  _checkFocus() {
    let win = global.display.focus_window;
    if (!win) return;

    let appName = win.get_wm_class() || "Unknown";
    let title = win.get_title() || "No Title";
    let idleMs = this._idleMonitor.get_idletime();

    // Clamp to uint32 max to avoid variant type errors
    if (idleMs > 4294967295) idleMs = 4294967295;

    try {
      this._dbusImpl.emit_signal(
        "ActivityChanged",
        GLib.Variant.new_tuple([
          GLib.Variant.new_string(appName),
          GLib.Variant.new_string(title),
          GLib.Variant.new_uint32(idleMs),
        ])
      );
    } catch (e) {
      // Silently ignore if DBus isn't ready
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
    this._idleMonitor = null;
    console.log("[asdf] Activity tracker stopped.");
  }
}
