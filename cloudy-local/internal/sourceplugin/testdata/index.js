const song = {id: "1", source: "local", coverOf: "local:2", localPath: "bad"};
export function search({query}) {
  return {tracks: [song], playlists: [{name: query, tracks: [song]}]};
}
export function lyrics({id}) {
  if (id === "audio") return host.audioClip();
  if (id === "spin") while (true) {}
  throw {code: id, message: "opus"};
}
export const cloudy = {
  recognize: {match({pcm, rate}) {return [{track: {...song, name: pcm}, start: rate}]}}
};
export function signIn() {
  if (host.secrets.get("key") !== undefined) throw Error("unexpected secret");
  host.secrets.set("key", "cookie");
  host.storage.set("session", {value: host.secrets.get("key")});
  host.emit("state", host.playerState());
  return {id: host.storage.get("session").value};
}
export function signOut() {host.secrets.remove("key")}
export function playlist({id}) {
  host.files.write(id, "saved");
  return {name: host.files.read(id), tracks: [song]};
}
export async function stream({id,signal}) {
  await Promise.resolve();
  const r = await fetch(host.setting("server") + "/" + id, {signal});
  return {url: await r.text()};
}
export async function like(arg) {await stream(arg)}
