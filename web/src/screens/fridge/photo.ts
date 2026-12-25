const longestSide = 1600;

/** Lets people take or choose a photo. Returns undefined when they change their mind. */
export function choosePhoto(): Promise<File | undefined> {
  return new Promise((resolve) => {
    // Web only: a native build needs the camera module of Expo here.
    const input = document.createElement("input");
    input.type = "file";
    input.accept = "image/*"; // with "capture", the iPad would open the camera without offering the library
    input.hidden = true;
    const done = (file?: File) => {
      input.remove();
      resolve(file);
    };
    input.onchange = () => done(input.files?.[0]);
    input.oncancel = () => done();
    document.body.append(input); // Safari may throw away a detached input while the camera is open
    input.click();
  });
}

/** Shrinks a photo in the browser, turns it upright and returns it as base64 encoded JPEG. */
export async function toBase64(file: File): Promise<string> {
  const url = URL.createObjectURL(file);
  try {
    const picture = new Image();
    picture.src = url;
    await picture.decode().catch(() => {
      throw new Error("This picture cannot be opened");
    });
    const scale = Math.min(1, longestSide / Math.max(picture.naturalWidth, picture.naturalHeight));
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(picture.naturalWidth * scale));
    canvas.height = Math.max(1, Math.round(picture.naturalHeight * scale));
    canvas.getContext("2d")?.drawImage(picture, 0, 0, canvas.width, canvas.height);
    const encoded = canvas.toDataURL("image/jpeg", 0.85).split(",")[1] ?? "";
    canvas.width = 0; // Safari keeps the memory of a canvas until it shrinks
    return encoded;
  } finally {
    URL.revokeObjectURL(url);
  }
}
