const BAR = 16 // px, a scrollbar

// Firefox lays its scrollbars over the content, where they would cover the last line of a
// console. Says how much room to leave for them next to a picture shown at its own size.
export function roomForBars(picture, view) {
  let across = picture.width > view.width
  const down = picture.height + (across ? BAR : 0) > view.height
  across ||= down && picture.width + BAR > view.width
  return { bottom: across ? BAR : 0, right: down ? BAR : 0 }
}
