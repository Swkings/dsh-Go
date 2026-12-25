package com.wails.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.os.IBinder

/** Only explicit user requests start a service. Never restart a guest on boot or process death. */
class EngineService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val manager = getSystemService(NotificationManager::class.java)
        val channel = "dsh-engine"
        manager.createNotificationChannel(NotificationChannel(channel, "本机引擎", NotificationManager.IMPORTANCE_LOW))
        val open = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val content = PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE)
        val notification = Notification.Builder(this, channel)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("DSH Go · 本机引擎")
            .setContentText(if (intent?.action == "install") "正在安装内置运行时" else "点按打开应用，管理或停止引擎")
            .setOngoing(true)
            .setContentIntent(content)
            .build()
        startForeground(1, notification)
        RuntimeBridge.begin(this, startId)
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        RuntimeBridge.destroyed(this)
        super.onDestroy()
    }
}
