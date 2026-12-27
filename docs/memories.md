# Loading old photos, texts and Instagram into the memories

Everything you put into the folder `data/memories` becomes a memory. The app looks there when it starts and then every ten minutes,
also in subfolders, and reads every file once. The originals are not changed.

```bash
mkdir -p data/memories && open data/memories     # on the Mac, in the project folder
```

On a Raspberry Pi the folder is `/var/lib/cooky/memories`. Copy files there with
`rsync -a --rsync-path="sudo rsync" --chown=cooky:cooky folder/ pi@raspberrypi.local:/var/lib/cooky/memories/`.

## Whose memory is it?

Put the files of each of you into a folder with the name that the app knows from the Macros tab, for example `data/memories/Alex` and
`data/memories/Kim`. Then the app shows the name, and the story can say "Alex wrote…". A folder of Instagram like `instagram-alex-2024-12-27` works,
too. Everything else belongs to both of you. Memories from Telegram know who has sent them.

## Texts

A `.txt` or `.md` file is one memory. For many texts, use a file that ends with `.json`:

```json
{
  "description": "Alex's notes",
  "texts": [
    "We got lost in Lisbon and found the best soup of our lives.",
    "2023-05-06 The cat ate the cake."
  ]
}
```

- Every text becomes a memory of its own. A date at its start, like `2023-05-06`, is the day when it happened.
- `description` helps Gemini to tell the story, and you can leave it out. When it names one of you, the texts are from that person.
- You can add texts to the file later, or move it: only new texts are read. A text that you have deleted in the app does not come back.
- When the file is not valid, the log says so (`grep "memory file" data/service.log`). Correct it, and the app reads it within ten minutes.

## Photos

1. In the Photos app on the Mac, select the pictures, then **File → Export → Export Photos…**
2. Choose **Photo Kind: JPEG**. HEIC pictures are not read, only mentioned in the log. The export keeps the date, and the app takes it from there.
3. Save them into `data/memories`, for example into `data/memories/Italy`.

A name such as `2024-07-31 beach.jpg` sets the date for a picture without one.

Pictures that are already there as HEIC can be converted on the Mac, also inside an export from Instagram, where they keep their
captions. This makes a JPEG next to each of them:

```bash
find data/memories -iname '*.heic' -exec sh -c 'for f; do sips -s format jpeg "$f" --out "${f%.*}.jpg"; done' _ {} +
```

## Instagram

Instagram gives you a copy of your posts and stories. This is the official way, and nobody needs your password.

1. In Instagram, open **Settings → Accounts Center → Your information and permissions → Download (or Export) your information**.
2. Choose your account and **only some of your information**: *Content* or *Media* (posts, stories, reels). Leave out the messages.
3. Choose **Download to device**, the date range **All time**, the media quality **High**, and, most important, the format **JSON**, not HTML.
4. Instagram sends a mail when the file is ready, after some hours or a few days. Download it soon, because the link expires.
5. Unzip it with a double click and move the folder into `data/memories`. If there are several ZIP files, unzip and move all of them.
   Exports of two people can lie next to each other, best each in a folder with the name of its owner.

What becomes a memory:

| In the export | Memory |
| :--- | :--- |
| Post with a photo | The first photo, the caption and the date |
| Post or story without a text, or with hardly any | The same, and Gemini describes the photo |
| Video or reel with a caption | The caption and the date; without a caption, nothing |
| Messages, profile pictures, archived and deleted posts, everything else | Nothing. The app does not read these files |

## The same photo twice

The app recognises a photo that comes back, for example from your library and from Instagram, also when it is smaller, compressed, lighter, or cropped
around its middle. Then there is one memory with all texts, the earliest date, and the names of everybody who has posted it. Gemini does not
have to describe a photo that has a caption somewhere.

A photo with a frame, stickers or a strong zoom, as in some stories, looks different and becomes a memory of its own. Delete one of them in the app:
it does not come back, and neither does another copy of it.

## Did it work?

New memories appear in the list on the Home screen. The log says how many there are:

```bash
grep "imported memories" data/service.log        # new=120 waiting_for_gemini=35
```

Texts and posts with a caption are ready at once. For photos without a text the app asks Gemini, about ten per minute, so a library
of 1,000 photos takes two hours. What is waiting is tried again every ten minutes.

## Afterwards

- **You can delete the files from `data/memories`.** The memories stay, with a small copy of each picture (600 pixels). Keep the originals
  somewhere else.
- **Do that before the next backup if you do not want the originals there.** The nightly backup copies the whole folder to `RCLONE_REMOTE`,
  also the parts of an export that the app does not read.
- To have a file read again, give it a new name.

**Privacy:** Gemini gets every photo that has no text or hardly any, and the text of one memory a day to tell its story. With a free Google AI Studio key,
Google may use what you send to improve its products.
