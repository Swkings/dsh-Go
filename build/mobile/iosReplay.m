#import "application_ios_delegate.h"

extern void dsh_replay_open(UIScene *, NSSet<UIOpenURLContext *> *);
extern void dsh_replay_disconnect(UIScene *);

@interface DSHReplaySceneDelegate : WailsSceneDelegate
@end

@implementation DSHReplaySceneDelegate
- (void)scene:(UIScene *)scene willConnectToSession:(UISceneSession *)session
      options:(UISceneConnectionOptions *)options {
    [super scene:scene willConnectToSession:session options:options];
    if (self.window) dsh_replay_open(scene, options.URLContexts);
}

- (void)scene:(UIScene *)scene openURLContexts:(NSSet<UIOpenURLContext *> *)contexts {
    dsh_replay_open(scene, contexts);
}

- (void)sceneDidDisconnect:(UIScene *)scene {
    dsh_replay_disconnect(scene);
}
@end

@interface DSHReplayAppDelegate : WailsAppDelegate
@end

@implementation DSHReplayAppDelegate
- (UISceneConfiguration *)application:(UIApplication *)app
    configurationForConnectingSceneSession:(UISceneSession *)session options:(UISceneConnectionOptions *)options {
    UISceneConfiguration *config = [super application:app configurationForConnectingSceneSession:session options:options];
    config.delegateClass = [DSHReplaySceneDelegate class];
    return config;
}
@end
