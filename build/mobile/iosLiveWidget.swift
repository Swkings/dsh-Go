import ActivityKit
import SwiftUI
import WidgetKit

@available(iOS 16.2, *)
struct DSHChatWidgets: WidgetBundle {
  var body: some Widget {
    DSHCompanionWidget()
    ChatLiveWidget()
  }
}

@available(iOS 16.2, *)
private struct ChatLiveWidget: Widget {
  var body: some WidgetConfiguration {
    ActivityConfiguration(for: ChatLiveAttributes.self) { context in
      let card = ChatLiveCard(context)
      HStack(spacing: 12) {
        card.icon.font(.title2)
        card.label
        Spacer(minLength: 0)
        Image(systemName: "chevron.right").foregroundStyle(.secondary)
      }
      .padding()
      .widgetURL(card.url)
    } dynamicIsland: { context in
      let card = ChatLiveCard(context)
      return DynamicIsland {
        DynamicIslandExpandedRegion(.leading) {
          card.icon.font(.title2)
        }
        DynamicIslandExpandedRegion(.center) {
          card.label
        }
      } compactLeading: {
        Image(systemName: "sparkles").foregroundStyle(.mint)
      } compactTrailing: {
        card.icon
      } minimal: {
        card.icon
      }
      .widgetURL(card.url)
      .keylineTint(card.tint)
    }
  }
}

@available(iOS 16.2, *)
private struct ChatLiveCard {
  let url: URL?
  let symbol: String
  let title: LocalizedStringKey
  let tint: Color

  init(_ context: ActivityViewContext<ChatLiveAttributes>) {
    let state = context.state
    url = ChatLiveState.baseURL.flatMap { URL(string: state.link(base: $0)) }
    switch state.phase {
    case .running:
      symbol = context.isStale ? "pause.fill" : "ellipsis.bubble.fill"
      title = context.isStale ? "live.stale" : "live.running"
      tint = context.isStale ? .secondary : .mint
    case .approval:
      symbol = "hand.raised.fill"
      title = "live.approval"
      tint = .orange
    case .question:
      symbol = "questionmark.bubble.fill"
      title = "live.question"
      tint = .orange
    }
  }

  var icon: some View {
    Image(systemName: symbol).foregroundStyle(tint).accessibilityLabel(Text(title))
  }

  var label: some View {
    VStack(alignment: .leading, spacing: 3) {
      Text(title).font(.headline).lineLimit(2)
      Text("live.open").font(.caption).foregroundStyle(.secondary).lineLimit(1)
    }
  }
}
