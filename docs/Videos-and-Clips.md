# Videos and clips

![Video page](images/video.jpg)

The video page has the player, the chat and the tools in one place. The bars under the player show how active the chat was; press them to jump there.

`.ts`, `.mkv` and `.flv` files may not play in a browser. **To MP4** converts them without quality loss.

## Chat

The chat follows the video. Press a line to jump to its moment, or search for a word or a nickname. The buttons below download the chat files. How to save the chat is described in [Twitch chat](Twitch-Chat.md).

## Moments

![Moments](images/moments.jpg)

The panel looks for places where the chat suddenly came alive. Laughter, excitement, raids and subscriptions count more than ordinary messages.

1. Open the **Moments** tab and choose how many to look for.
2. Watch a moment with the play button.
3. Switch on those you want, choose how to cut and where to put them, and press **Create clips: N**.

The chat must be saved with **All data, .jsonl**.

## Cutting

Open the **Cut** tab, go to the beginning and press **Set IN here**, then go to the end and press **Set OUT here**.

| How to cut | What happens |
|---|---|
| Fast, without quality loss | takes seconds. The start is moved to the nearest key frame, so there may be a little extra |
| Exact to the frame | the clip is encoded again, which takes longer |

The clip is placed next to the video or into a folder of your choice. The original does not change.

## Joining

Select two or more videos in the library and press **Merge**. They are joined from the oldest to the newest without encoding, and so are their chats. All of them must have the same format; convert them to MP4 first if they do not. The source videos can be deleted afterwards if everything worked.

Videos with a different picture size or codec may join badly. Check the result before you delete the sources.

## Compression

Makes a file smaller by encoding it again.

| Setting | Choice |
|---|---|
| Codec | H.264 plays everywhere, H.265 is smaller |
| Strength | light, balanced, strong |
| Frame height | do not change, 1080, 720, 540 or 480. A small picture is never enlarged |
| Replace the original | the original is deleted only if the new file is really smaller |

Files are processed one at a time, which takes long on a weak processor. **Settings → Recording → Compress by itself after, days** compresses old temporary recordings automatically; kept videos are not touched.

## Progress

**Activity** shows running and waiting jobs with the progress and the time left. The current one is also shown at the top of every page.

![Activity](images/activity.jpg)
