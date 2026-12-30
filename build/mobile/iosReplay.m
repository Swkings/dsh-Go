#import "application_ios_delegate.h"
#import <UserNotifications/UserNotifications.h>

extern void dsh_chat_alert_install(void);
extern void dsh_chat_live_open(const char *);
extern void dsh_chat_live_active(void);
extern void dsh_chat_alert_launch(const char *, double);

extern void dsh_replay_open(UIScene *, NSSet<UIOpenURLContext *> *);
extern void dsh_replay_disconnect(UIScene *);
extern void dsh_share_scene(BOOL);
extern void dsh_widget_open(void);
extern BOOL dsh_handle_shortcut(UIApplicationShortcutItem *);

static void openContext(UIScene *scene, NSSet<UIOpenURLContext *> *contexts) {
    if (contexts.count != 1) return;
    NSURL *url = contexts.anyObject.URL;
    if (url.isFileURL) {
        dsh_replay_open(scene, contexts);
    } else if ([url.absoluteString isEqualToString:[NSBundle.mainBundle objectForInfoDictionaryKey:@"DSHCompanionURL"]]) {
        // Do not block the UIKit launch handshake on the Go runtime.
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
            dsh_widget_open();
        });
    } else {
        dsh_chat_live_open(url.absoluteString.UTF8String);
    }
}

@interface DSHReplaySceneDelegate : WailsSceneDelegate
@end

@implementation DSHReplaySceneDelegate
- (void)scene:(UIScene *)scene willConnectToSession:(UISceneSession *)session
      options:(UISceneConnectionOptions *)options {
    [super scene:scene willConnectToSession:session options:options];
    UNNotificationResponse *response = options.notificationResponse;
    if (self.window && [response.actionIdentifier isEqualToString:UNNotificationDefaultActionIdentifier]) {
        dsh_chat_alert_launch(response.notification.request.identifier.UTF8String,
                              response.notification.date.timeIntervalSinceReferenceDate);
    }
    if (self.window && options.shortcutItem) dsh_handle_shortcut(options.shortcutItem);
    else if (self.window) openContext(scene, options.URLContexts);
}

- (void)windowScene:(UIWindowScene *)scene performActionForShortcutItem:(UIApplicationShortcutItem *)item
      completionHandler:(void (^)(BOOL))completionHandler {
    completionHandler(dsh_handle_shortcut(item));
}

- (void)scene:(UIScene *)scene openURLContexts:(NSSet<UIOpenURLContext *> *)contexts {
    openContext(scene, contexts);
}

- (void)sceneDidBecomeActive:(UIScene *)scene {
    [super sceneDidBecomeActive:scene];
    dsh_chat_live_active();
}

- (void)sceneWillEnterForeground:(UIScene *)scene {
    [super sceneWillEnterForeground:scene];
    dsh_share_scene(YES);
}

- (void)sceneDidEnterBackground:(UIScene *)scene {
    dsh_share_scene(NO);
    [super sceneDidEnterBackground:scene];
}

- (void)sceneDidDisconnect:(UIScene *)scene {
    dsh_share_scene(NO);
    dsh_replay_disconnect(scene);
}
@end

@interface DSHReplayAppDelegate : WailsAppDelegate
@end

@implementation DSHReplayAppDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    BOOL started = [super application:app didFinishLaunchingWithOptions:options];
    // Wails installs its own notification delegate during super.
    if (started) dsh_chat_alert_install();
    return started;
}

- (UISceneConfiguration *)application:(UIApplication *)app
    configurationForConnectingSceneSession:(UISceneSession *)session options:(UISceneConnectionOptions *)options {
    UISceneConfiguration *config = [super application:app configurationForConnectingSceneSession:session options:options];
    config.delegateClass = [DSHReplaySceneDelegate class];
    return config;
}
@end
