// Makes pictures fit for the AI: photos of a phone are far larger than it needs.
const maxSide = 2400, maxSize = 4 << 20;

/** A picture as PNG or JPEG of a sensible size; every other file as it is. */
export async function shrink(file) {
  if (!file.type.startsWith('image/')) return file;
  const fine = /^image\/(png|jpeg)$/.test(file.type), pasted = /^image\.png$/i.test(file.name);
  const name = pasted ? `Screenshot ${new Date().toTimeString().slice(0, 8).replaceAll(':', '-')}.png` : file.name;
  let picture;
  try { picture = await createImageBitmap(file); } catch { return file; } // the server says what is wrong with it
  const scale = Math.min(1, maxSide / Math.max(picture.width, picture.height));
  if (fine && scale === 1 && file.size <= maxSize) return pasted ? new File([file], name, { type: file.type }) : file;
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(picture.width * scale);
  canvas.height = Math.round(picture.height * scale);
  const g = canvas.getContext('2d');
  g.fillStyle = '#fff'; // JPEG knows no transparency
  g.fillRect(0, 0, canvas.width, canvas.height);
  g.drawImage(picture, 0, 0, canvas.width, canvas.height);
  const as = (type) => new Promise((done) => { canvas.toBlob(done, type, 0.9); });
  let data = file.type === 'image/jpeg' ? null : await as('image/png'); // text stays sharp
  if (!data || data.size > maxSize) data = await as('image/jpeg');
  return data ? new File([data], name.replace(/\.[^.]*$/, '') + (data.type === 'image/png' ? '.png' : '.jpg'), { type: data.type }) : file;
}
