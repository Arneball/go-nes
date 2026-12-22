import AVFoundation
import Foundation

/// One cycle of a designed waveform: the amplitude (0 to 1) and phase (in
/// radians) of each of its harmonics. Mirrors nes.Wave.
struct Wave: Codable, Equatable, Sendable {
    static let harmonics = 16

    var amp: [Float]
    var phase: [Float]

    /// The wave's shape over one cycle, `count` points scaled to -1...1.
    func samples(_ count: Int) -> [Float] {
        var out = [Float](repeating: 0, count: count)
        for k in 0..<min(amp.count, phase.count) where amp[k] != 0 {
            for i in 0..<count {
                let x = 2 * Float.pi * Float((k + 1) * i) / Float(count) + phase[k]
                out[i] += amp[k] * sin(x)
            }
        }
        let peak = out.map(abs).max() ?? 0
        return peak > 0 ? out.map { $0 / peak } : out
    }
}

/// A design for every channel: what the bass, melody and drums sound like
/// when their voice is Custom. Mirrors nes.SoundSet.
struct SoundSet: Codable, Equatable, Sendable {
    var triangle: Wave
    /// A wave per pulse duty: 12.5%, 25%, 50%, 75%.
    var pulse: [Wave]
    /// How much the melody's volume steps are rounded off, in seconds.
    var smoothing: Float
    /// The drums' brightness, 0 (dull) to 1 (bright), and level (1 as on
    /// the console).
    var noiseTone: Float
    var noiseLevel: Float

    enum CodingKeys: String, CodingKey {
        case triangle, pulse, smoothing
        case noiseTone = "noise_tone"
        case noiseLevel = "noise_level"
    }

    /// The design that sounds like the console, from the core.
    static let console: SoundSet = decodeCString(nes_default_sound_set())!

    var json: String {
        String(data: (try? JSONEncoder().encode(self)) ?? Data(), encoding: .utf8) ?? "{}"
    }
}

/// A named starting wave for a design.
struct WavePreset: Decodable, Sendable {
    let name: String
    let wave: Wave

    /// The presets, from the core.
    static let all: [WavePreset] = decodeCString(nes_sound_presets()) ?? []
}

/// Decodes JSON from a C string the core allocated, and frees it.
private func decodeCString<T: Decodable>(_ string: UnsafeMutablePointer<CChar>?) -> T? {
    guard let string else { return nil }
    defer { free(string) }
    return try? JSONDecoder().decode(T.self, from: Data(String(cString: string).utf8))
}

/// Which part of the sound a test note plays.
enum SoundPart: Int, CaseIterable, Sendable {
    case bass, melody, drums

    var name: String { ["Bass", "Melody", "Drums"][rawValue] }
}

/// Plays short test phrases of a design, made by the core.
@MainActor
final class TestNotePlayer {
    private var player: AVAudioPlayer?

    /// Plays a phrase on `part` (the melody at `duty`), with `set`.
    func play(_ part: SoundPart, duty: Int, set: SoundSet) {
        let json = set.json
        Task.detached(priority: .userInitiated) {
            var length: Int32 = 0
            // the part's voice is Custom; the others are silent anyway
            let rendered = json.withCString {
                nes_render_test_note(UnsafeMutablePointer(mutating: $0), 3, 3, 2,
                                     Int32(part.rawValue), Int32(duty), 48000, &length)
            }
            guard let bytes = rendered else { return }
            let wav = Data(bytes: bytes, count: Int(length))
            free(bytes)
            await MainActor.run {
                self.player = try? AVAudioPlayer(data: wav)
                self.player?.volume = Float(AppSettings.shared.volume)
                self.player?.play()
            }
        }
    }
}
