import AppKit
import SwiftUI

/// The Sound Designer window: shapes what Custom voices sound like. Every
/// change is heard at once in running games whose voice is Custom.
@MainActor
final class SoundDesignerWindowController: NSWindowController {
    private static var shared: SoundDesignerWindowController?

    /// Opens the Sound Designer, or brings it to the front.
    static func show() {
        if shared == nil {
            shared = SoundDesignerWindowController()
        }
        shared?.showWindow(nil)
    }

    private init() {
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 560, height: 660),
            styleMask: [.titled, .closable, .miniaturizable],
            backing: .buffered, defer: false)
        window.title = "Sound Designer"
        window.isReleasedWhenClosed = false
        window.tabbingMode = .disallowed
        super.init(window: window)
        window.contentView = NSHostingView(rootView: SoundDesignerView())
        window.setFrameAutosaveName("SoundDesignerWindow")
        if !window.setFrameUsingName("SoundDesignerWindow") {
            window.center()
        }
        // the saved frame keeps its position; the size is the content's
        window.setContentSize(NSSize(width: 560, height: 660))
    }

    required init?(coder: NSCoder) { fatalError("not used") }

    override func showWindow(_ sender: Any?) {
        super.showWindow(sender)
        window?.makeKeyAndOrderFront(sender)
        NSApp.activate()
    }
}

private struct SoundDesignerView: View {
    @Bindable private var settings = AppSettings.shared
    @State private var part = SoundPart.melody
    @State private var duty = 2
    @State private var player = TestNotePlayer()

    private var display: Binding<DisplayOptions> { $settings.display }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Picker("Part", selection: $part) {
                ForEach(SoundPart.allCases, id: \.self) { Text($0.name).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()

            switch part {
            case .bass: bass
            case .melody: melody
            case .drums: drums
            }

            Spacer(minLength: 0)
            HStack {
                Toggle("Play in games", isOn: inGames)
                    .help("Use this design in place of the \(part.name.lowercased())'s current voice")
                Spacer()
                Button("Reset") { reset() }
                    .help("Go back to the console's own sound for the \(part.name.lowercased())")
                Button {
                    player.play(part, duty: duty, set: settings.display.soundSet)
                } label: {
                    Label("Play Test Note", systemImage: "play.fill")
                }
                .keyboardShortcut(.space, modifiers: [])
            }
        }
        .padding(20)
        .frame(width: 560, height: 660)
    }

    // MARK: Parts

    private var bass: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("The triangle channel, which most games use for the bass line.")
                .foregroundStyle(.secondary)
            WaveEditor(wave: edited(\.soundSet.triangle) { $0.triangleVoice = .custom })
        }
    }

    private var melody: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("The two pulse channels: melody and harmony. Games switch between four duty settings for expression; each can have its own wave.")
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Text("Duty")
                Picker("Duty", selection: $duty) {
                    ForEach(0..<4) { Text(["12.5%", "25%", "50%", "75%"][$0]).tag($0) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                Spacer()
                Button("Use for All Duties") {
                    let wave = settings.display.soundSet.pulse[duty]
                    settings.display.soundSet.pulse = Array(repeating: wave, count: 4)
                    settings.display.pulseVoice = .custom
                }
            }
            WaveEditor(wave: edited(\.soundSet.pulse[duty]) { $0.pulseVoice = .custom })
            LabeledContent("Smoothing") {
                HStack {
                    Slider(value: edited(\.soundSet.smoothing) { $0.pulseVoice = .custom }, in: 0...0.05)
                    Text("\(Int(settings.display.soundSet.smoothing * 1000)) ms")
                        .monospacedDigit()
                        .frame(width: 44, alignment: .trailing)
                }
            }
            .help("Rounds off the game's volume steps: softer attacks and fades")
        }
    }

    private var drums: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("The noise channel: drums, cymbals and effects. Noise is random, so it has tone controls instead of a wave.")
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Form {
                LabeledContent("Tone") {
                    HStack {
                        Text("Dull").foregroundStyle(.secondary)
                        Slider(value: edited(\.soundSet.noiseTone) { $0.noiseVoice = .custom }, in: 0...1)
                        Text("Bright").foregroundStyle(.secondary)
                    }
                }
                LabeledContent("Level") {
                    HStack {
                        Text("Quiet").foregroundStyle(.secondary)
                        Slider(value: edited(\.soundSet.noiseLevel) { $0.noiseVoice = .custom }, in: 0...2)
                        Text("Loud").foregroundStyle(.secondary)
                    }
                }
            }
            .formStyle(.grouped)
        }
    }

    // MARK: Helpers

    /// A binding to part of the settings that, when changed, also switches
    /// the part's voice to Custom, so the change is heard in games.
    private func edited<T>(_ path: WritableKeyPath<DisplayOptions, T>,
                           custom: @escaping (inout DisplayOptions) -> Void) -> Binding<T> {
        Binding {
            settings.display[keyPath: path]
        } set: { value in
            var display = settings.display
            display[keyPath: path] = value
            custom(&display)
            settings.display = display
        }
    }

    private var inGames: Binding<Bool> {
        Binding {
            switch part {
            case .bass: settings.display.triangleVoice == .custom
            case .melody: settings.display.pulseVoice == .custom
            case .drums: settings.display.noiseVoice == .custom
            }
        } set: { on in
            switch part {
            case .bass: settings.display.triangleVoice = on ? .custom : .original
            case .melody: settings.display.pulseVoice = on ? .custom : .original
            case .drums: settings.display.noiseVoice = on ? .custom : .original
            }
        }
    }

    private func reset() {
        let console = SoundSet.console
        switch part {
        case .bass: settings.display.soundSet.triangle = console.triangle
        case .melody:
            settings.display.soundSet.pulse = console.pulse
            settings.display.soundSet.smoothing = console.smoothing
        case .drums:
            settings.display.soundSet.noiseTone = console.noiseTone
            settings.display.soundSet.noiseLevel = console.noiseLevel
        }
    }
}

/// Edits a wave: a preview of its shape, a bar for each harmonic's
/// strength, and presets to start from.
private struct WaveEditor: View {
    @Binding var wave: Wave

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Shape").font(.headline)
                Spacer()
                Menu("Presets") {
                    ForEach(WavePreset.all, id: \.name) { preset in
                        Button(preset.name) { wave = preset.wave }
                    }
                }
                .fixedSize()
            }
            WavePreview(wave: wave)
                .frame(height: 110)
            Text("Harmonics").font(.headline)
            HarmonicBars(wave: $wave)
                .frame(height: 150)
            Text("Drag across the bars to set each harmonic's strength: the 1st is the note itself, higher ones add brightness. Odd harmonics sound hollow, like a clarinet; all of them, like a sawtooth.")
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Two cycles of a wave.
private struct WavePreview: View {
    let wave: Wave

    var body: some View {
        Canvas { context, size in
            let points = wave.samples(256)
            var path = Path()
            for cycle in 0..<2 {
                for (i, v) in points.enumerated() {
                    let x = (CGFloat(cycle * points.count + i) / CGFloat(2 * points.count)) * size.width
                    let y = (1 - CGFloat(v)) / 2 * (size.height - 8) + 4
                    if cycle == 0 && i == 0 {
                        path.move(to: CGPoint(x: x, y: y))
                    } else {
                        path.addLine(to: CGPoint(x: x, y: y))
                    }
                }
            }
            var axis = Path()
            axis.move(to: CGPoint(x: 0, y: size.height / 2))
            axis.addLine(to: CGPoint(x: size.width, y: size.height / 2))
            context.stroke(axis, with: .color(.secondary.opacity(0.4)), lineWidth: 1)
            context.stroke(path, with: .color(.accentColor), lineWidth: 2)
        }
        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 6))
    }
}

/// A bar per harmonic; dragging across them paints their heights.
private struct HarmonicBars: View {
    @Binding var wave: Wave

    var body: some View {
        GeometryReader { geometry in
            let count = Wave.harmonics
            let width = geometry.size.width / CGFloat(count)
            let height = geometry.size.height - 16
            ZStack(alignment: .topLeading) {
                Canvas { context, _ in
                    for k in 0..<count {
                        let amp = CGFloat(k < wave.amp.count ? wave.amp[k] : 0)
                        let bar = CGRect(x: CGFloat(k) * width + 3, y: height * (1 - amp),
                                         width: width - 6, height: max(height * amp, 1))
                        context.fill(Path(roundedRect: bar, cornerRadius: 2), with: .color(.accentColor))
                        context.draw(Text("\(k + 1)").font(.caption2).foregroundStyle(.secondary),
                                     at: CGPoint(x: (CGFloat(k) + 0.5) * width, y: height + 8))
                    }
                }
            }
            .contentShape(Rectangle())
            .gesture(DragGesture(minimumDistance: 0).onChanged { drag in
                let k = Int(drag.location.x / width)
                guard (0..<count).contains(k), k < wave.amp.count else { return }
                let amp = Float(min(max(1 - drag.location.y / height, 0), 1))
                var changed = wave
                changed.amp[k] = (amp * 50).rounded() / 50
                if changed != wave {
                    wave = changed
                }
            })
        }
        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 6))
    }
}
