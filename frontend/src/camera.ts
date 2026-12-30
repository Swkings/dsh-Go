export interface CameraBridge {
  postMessage(command: "take"): void
  onmessage: ((event: MessageEvent<string | ArrayBuffer>) => void) | null
}

declare global {
  interface Window {
    dshCamera?: CameraBridge
  }
}

// Android sends only PhotoFile's re-encoded chunks. A cancelled capture
// cannot replace the draft or be claimed by another composer.
export function takePhoto(camera: CameraBridge, number: number) {
  return new Promise<File | undefined>((resolve, reject) => {
    if (camera.onmessage) return reject()
    const parts: BlobPart[] = []
    const fail = () => {
      camera.onmessage = null
      reject()
    }
    camera.onmessage = ({ data }) => {
      if (data === "cancel") {
        camera.onmessage = null
        return resolve(undefined)
      }
      if (!(data instanceof ArrayBuffer) || data.byteLength < 3) return fail()
      const [status, flags] = new Uint8Array(data, 0, 2)
      if (status !== 0 || flags > 3) return fail()
      parts.push(new Uint8Array(data, 2))
      if (flags & 2) {
        camera.onmessage = null
        const png = flags & 1
        const name = "image-" + number + (png ? ".png" : ".jpg")
        resolve(new File(parts, name, { type: png ? "image/png" : "image/jpeg" }))
      }
    }
    try {
      camera.postMessage("take")
    } catch {
      fail()
    }
  })
}
