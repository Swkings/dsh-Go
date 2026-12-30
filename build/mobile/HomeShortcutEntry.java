package com.wails.app;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;

public final class HomeShortcutEntry extends Activity {
    // Both Activities run in the app process on its main thread.
    private static final HomeShortcutPolicy launches = new HomeShortcutPolicy();

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (state == null && !fromHistory(getIntent())) {
            String ticket = launches.issue(getIntent().getAction());
            if (ticket != null) {
                startActivity(new Intent(this, MainActivity.class).setAction(ticket)
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP
                                | Intent.FLAG_ACTIVITY_SINGLE_TOP));
            }
        }
        finish();
    }

    static String take(Intent intent) {
        return fromHistory(intent) ? null : launches.take(intent.getAction());
    }

    private static boolean fromHistory(Intent intent) {
        return (intent.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0;
    }
}
