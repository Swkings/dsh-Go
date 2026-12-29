// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest"
import { agentImageLimits, fitAgentImages } from "./agentImages"

const limits = {
  mediaTypes: ["image/png", "image/jpeg", "image/gif", "image/webp"],
  maxImageBytes: 2 * 1024 * 1024,
  maxMessageImageBytes: 2 * 1024 * 1024,
  maxImagesPerMessage: 8,
  maxImageDimension: 8000,
  maxImagePixels: 64_000_000,
}
const shot = { name: "view.png", mediaType: "image/png", data: "YWJj" }

// jsdom has no image or canvas codec. Vary the decoder size and encoded
// byte counts independently to exercise the same decisions as shrinkImage.
function codecs(width: number, height: number, alpha = 255, size = () => 10) {
  const close = vi.fn()
  const decode = vi.fn().mockResolvedValue({ width, height, close })
  vi.stubGlobal("createImageBitmap", decode)
  const drawImage = vi.fn()
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(function (this: HTMLCanvasElement) {
    return {
      canvas: this,
      drawImage,
      getImageData: () => ({ data: [0, 0, 0, 255, 0, 0, 0, alpha] }),
    } as unknown as CanvasRenderingContext2D
  })
  const encode = vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((done, type) => {
    done(new Blob([new Uint8Array(size())], { type }))
  })
  return { decode, close, drawImage, encode }
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

test("requires the host's complete image limits before treating picked files as inline pictures", () => {
  expect(agentImageLimits({ ...limits, mediaTypes: [...limits.mediaTypes, 7] })).toEqual(limits)
  for (const raw of [null, {}, { limits }, { ...limits, maxImageBytes: 1.5 }, { ...limits, mediaTypes: [] }]) {
    expect(agentImageLimits(raw)).toBeUndefined()
  }
})

test("small originals keep exact bytes and names up to 256 UTF-16 units", async () => {
  const { close, drawImage } = codecs(12, 34)
  const name = "a".repeat(256)
  expect(await fitAgentImages([{ ...shot, name }, { ...shot, name: name + "x" }], limits)).toEqual([
    { mediaType: shot.mediaType, name, base64: shot.data },
    { mediaType: shot.mediaType, base64: shot.data },
  ])
  expect(close).toHaveBeenCalledTimes(2)
  expect(drawImage).not.toHaveBeenCalled()
})

test.each([
  [8000, 64_000_000, 2048, 1152],
  [1600, 4_000_000, 1600, 900],
  [2048, 1_001_000, 1000, 563],
  [200, 100_000, 200, 113],
])("fits the long side and pixel cap (%i, %i) using opaque JPEG", async (maxImageDimension, maxImagePixels, w, h) => {
  const { drawImage, encode } = codecs(3200, 1800)
  const [item] = await fitAgentImages([shot], { ...limits, maxImageDimension, maxImagePixels })
  expect(drawImage.mock.calls[0].slice(1)).toEqual([0, 0, w, h])
  expect(encode).toHaveBeenCalledWith(expect.any(Function), "image/jpeg", 0.82)
  expect(item.mediaType).toBe("image/jpeg")
})

test("a shared byte budget resizes earlier images again, from the originals", async () => {
  const sizes = [10, 11, 7, 9]
  const { drawImage, close } = codecs(3000, 3000, 255, () => sizes.shift()!)
  const group = await fitAgentImages([shot, shot], { ...limits, maxMessageImageBytes: 21 })
  expect(drawImage.mock.calls.map(call => call[3])).toEqual([2048, 2048, 1536, 1536])
  expect(group.map(item => atob(item.base64).length)).toEqual([7, 9])
  expect(close).toHaveBeenCalledTimes(4)
})

test("an irreducible per-image excess stops at 512, even with room left in the message", async () => {
  const { drawImage } = codecs(4000, 1)
  await expect(fitAgentImages([shot], { ...limits, maxImageBytes: 9 })).rejects.toThrow("图片仍然过大")
  expect(drawImage.mock.calls.map(call => call.slice(3))).toEqual([
    [2048, 1], [1536, 1], [1152, 1], [864, 1], [648, 1], [512, 1],
  ])
})

test("GIF is flattened, transparent PNG is preferred unless larger than 1080 KiB", async () => {
  const sizes = [3, 1080 * 1024 + 1, 7]
  const { encode } = codecs(4, 5, 120, () => sizes.shift()!)
  const gif = { ...shot, mediaType: "image/gif" }
  const fitted = await fitAgentImages([gif, gif], limits)
  expect(encode.mock.calls.map(call => call[1])).toEqual(["image/png", "image/png", "image/jpeg"])
  expect(fitted.map(item => item.mediaType)).toEqual(["image/png", "image/jpeg"])
})

test("respects format restrictions and never sends the browser's unsupported encoder fallback", async () => {
  const { encode } = codecs(3200, 1800)
  const [item] = await fitAgentImages([shot], { ...limits, mediaTypes: ["image/png"] })
  expect(item.mediaType).toBe("image/png")
  encode.mockImplementationOnce(done => done(new Blob(["x"], { type: "image/png" })))
  await expect(fitAgentImages([shot], { ...limits, mediaTypes: ["image/webp"] })).rejects.toThrow("不支持此图片格式")
})
