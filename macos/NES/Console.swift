import Foundation

/// A running game: a thin wrapper around the Go core's C API (libnes).
///
/// Opening a ROM resumes it where it was last left; closing it saves its
/// state. Saves live in ~/.nes, shared with the GLFW version.
///
/// Not thread-safe: once handed to the EmulationLoop, it is used only on
/// the emulation thread.
final class Console: @unchecked Sendable {
    static let width = 256
    static let height = 240

    struct Buttons: OptionSet, Sendable {
        let rawValue: UInt8
        static let a = Buttons(rawValue: 1 << 0)
        static let b = Buttons(rawValue: 1 << 1)
        static let select = Buttons(rawValue: 1 << 2)
        static let start = Buttons(rawValue: 1 << 3)
        static let up = Buttons(rawValue: 1 << 4)
        static let down = Buttons(rawValue: 1 << 5)
        static let left = Buttons(rawValue: 1 << 6)
        static let right = Buttons(rawValue: 1 << 7)
    }

    struct OpenError: LocalizedError {
        let message: String
        var errorDescription: String? { message }
    }

    let url: URL
    private var handle: UInt

    init(url: URL) throws {
        var errbuf = [CChar](repeating: 0, count: 512)
        let h = url.path.withCString { path in
            nes_open(UnsafeMutablePointer(mutating: path), &errbuf, Int32(errbuf.count))
        }
        guard h != 0 else {
            let message = errbuf.withUnsafeBufferPointer { String(cString: $0.baseAddress!) }
            throw OpenError(message: message)
        }
        self.url = url
        self.handle = h
    }

    /// Saves the game's state, to resume it next time, and frees it.
    func close() {
        guard handle != 0 else { return }
        nes_close(handle)
        handle = 0
    }

    func reset() { nes_reset(handle) }

    func stepFrame() { nes_step_frame(handle) }

    /// Shows the picture this many frames ahead of the game (0: none).
    func setRunAhead(_ frames: Int) { nes_set_run_ahead(handle, Int32(frames)) }

    /// Whether at most 8 sprites are drawn on a scanline, as on the NES.
    func setSpriteLimit(_ on: Bool) { nes_set_sprite_limit(handle, on) }

    var frameCount: UInt64 { nes_frame_count(handle) }

    /// The console's TV system; opening a game picks the one it was made for.
    var region: Region {
        get { Region(rawValue: Int(nes_region(handle))) ?? .ntsc }
        set { nes_set_region(handle, Int32(newValue.rawValue)) }
    }

    /// Frames per second: about 60.1 (NTSC) or 50.0 (PAL, Dendy).
    var frameRate: Double { nes_frame_rate(handle) }

    /// Copies the last finished frame, 256x240 RGBA, to `pixels`.
    func copyFrame(to pixels: UnsafeMutablePointer<UInt8>) {
        nes_copy_frame(handle, pixels)
    }

    func setButtons(_ buttons: Buttons, player: Int) {
        nes_set_buttons(handle, Int32(player), buttons.rawValue)
    }

    /// Sets the audio sample rate and resets the audio filters.
    func setSampleRate(_ rate: Double) { nes_set_sample_rate(handle, rate) }

    /// Nudges the sample rate without resetting the filters.
    func adjustSampleRate(_ rate: Double) { nes_adjust_sample_rate(handle, rate) }

    /// Moves stereo frames produced so far into `buffer`, as interleaved
    /// left and right samples; returns how many frames.
    func readAudio(into buffer: UnsafeMutableBufferPointer<Float>) -> Int {
        Int(nes_read_audio(handle, buffer.baseAddress, Int32(buffer.count / 2)))
    }

    /// Sets how the sound channels sound.
    func setVoices(triangle: TriangleVoice, pulse: PulseVoice, noise: NoiseVoice) {
        nes_set_voices(handle, Int32(triangle.rawValue), Int32(pulse.rawValue), Int32(noise.rawValue))
    }

    /// Sets the design Custom voices play.
    func setSoundSet(_ set: SoundSet) {
        set.json.withCString { nes_set_sound_set(handle, UnsafeMutablePointer(mutating: $0)) }
    }

    /// Spreads the sound channels across the stereo field: 0 mono, 1 widest.
    func setStereoWidth(_ width: Double) { nes_set_stereo_width(handle, width) }

    @discardableResult
    func save(slot: Int) -> Bool { nes_save_slot(handle, Int32(slot)) == 0 }

    @discardableResult
    func load(slot: Int) -> Bool { nes_load_slot(handle, Int32(slot)) == 0 }
}

extension Console {
    /// Applies the voices chosen in the settings.
    func setVoices(_ options: DisplayOptions) {
        setVoices(triangle: options.triangleVoice, pulse: options.pulseVoice, noise: options.noiseVoice)
    }
}
