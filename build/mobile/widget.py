"""Wire the launcher widget into both generated Wails Android hosts."""

import json
import shutil
import xml.etree.ElementTree as ET
from pathlib import Path

HERE = Path(__file__).resolve().parent
APP = HERE.parents[1] / "app"


def install(source, app, android):
    receiver = ET.SubElement(app, "receiver", {
        android + "name": ".CompanionWidget", android + "exported": "false",
        android + "label": "@string/companion_widget_label",
    })
    ET.SubElement(ET.SubElement(receiver, "intent-filter"), "action",
                  {android + "name": "android.appwidget.action.APPWIDGET_UPDATE"})
    ET.SubElement(receiver, "meta-data", {
        android + "name": "android.appwidget.provider", android + "resource": "@xml/companion_widget_info",
    })
    shutil.copyfile(HERE / "CompanionWidget.java", source / "java/com/wails/app/CompanionWidget.java")
    original = APP / "android/app/src/main/res"
    for path in ("layout/companion_widget.xml", "xml/companion_widget_info.xml", "drawable/companion_widget_bg.xml",
                 "drawable-nodpi/companion_widget_happy.png", "drawable-nodpi/companion_widget_idle.png",
                 "drawable-nodpi/companion_widget_sleeping.png"):
        target = source / "res" / path
        target.parent.mkdir(exist_ok=True)
        shutil.copyfile(original / path, target)

    for lang in ("en", "zh", "ja", "ko", "es", "ru"):
        folder = "values" if lang == "en" else "values-" + lang
        labels = ET.parse(original / folder / "companion_widget_strings.xml")
        strings = json.loads((APP / f"lib/l10n/parts/companion_{lang}.arb").read_bytes())
        for activity, key in (("idle", "Idle"), ("play", "Playing"), ("rest", "Resting"), ("snack", "Snacking")):
            label = ET.SubElement(labels.getroot(), "string", name="companion_widget_status_" + activity)
            label.text = strings["companionStatus" + key].replace("'", "\\'")
        (source / "res" / folder).mkdir(exist_ok=True)
        labels.write(source / "res" / folder / "companion_widget_strings.xml", encoding="utf-8", xml_declaration=True)


def wire_activity(text):
    # A widget or launcher shortcut can be tapped before the first document has loaded, or while a
    # singleTask Activity is already running. Never forward Intent extras to JS.
    start = "bridge.initialize();"
    loaded = "bridge.onPageFinished(url);"
    before = "public void onPageFinished(WebView view, String url) {"
    field = "private WebView webView;"
    if any(text.count(marker) != 1 for marker in (start, loaded, before, field)) or "void onNewIntent(" in text:
        raise SystemExit("Review widget dispatch against the new Wails Activity")
    text = text.replace(field, field + """
    private boolean companionPending;
    private String homePending;
    private boolean companionReady;

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        takeLauncherAction(intent);
    }

    private void takeLauncherAction(Intent intent) {
        String shortcut = HomeShortcutEntry.take(intent);
        if (shortcut == null && !CompanionWidget.OPEN.equals(intent.getAction())) return;
        if (shortcut != null && shortcut.startsWith("alert.")) {
            homePending = null;
            companionPending = false;
            ChatAlerts.clicked(shortcut.substring("alert.".length()));
            return;
        }
        homePending = shortcut;
        companionPending = shortcut == null;
        openLauncherAction();
    }

    private void openLauncherAction() {
        if (!companionReady || !(WAILS_SCHEME + "://" + WAILS_HOST + "/").equals(webView.getUrl())) return;
        if (homePending != null) {
            String action = org.json.JSONObject.quote(homePending);
            homePending = null;
            webView.evaluateJavascript("window.dshHomeShortcut = " + action
                    + "; window.dispatchEvent(new Event('dsh:home-shortcut'))", null);
        } else if (companionPending) {
            companionPending = false;
            webView.evaluateJavascript("window.dshCompanionPending = true; window.dispatchEvent(new Event('dsh:open-companion'))", null);
        }
    }""")
    text = text.replace(start, """CompanionWidget.attach(this);
        HomeShortcuts.attach(this);
        ChatAlerts.attach(this);
        if (savedInstanceState == null) takeLauncherAction(getIntent());
        """ + start)
    text = text.replace(before, """public void onPageStarted(WebView view, String url, android.graphics.Bitmap favicon) {
                companionReady = false;
                super.onPageStarted(view, url, favicon);
            }

            @Override
            """ + before)
    return text.replace(loaded, loaded + """
                companionReady = (WAILS_SCHEME + "://" + WAILS_HOST + "/").equals(url);
                openLauncherAction();""")
