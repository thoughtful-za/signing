// Rules for renaming a saved API key. They match the server: trim, not empty,
// at most 80 characters, and no line breaks or other hidden characters.

export const KEY_NAME_MAX = 80;

export function cleanKeyName(raw: string): string {
  return raw.trim();
}

export function validateKeyName(raw: string): string | null {
  const name = cleanKeyName(raw);
  if (!name) return "Enter a name for this key.";
  if (/\p{Cc}/u.test(name)) return "The key name cannot contain line breaks or other hidden characters.";
  if ([...name].length > KEY_NAME_MAX) return "Use 80 characters or fewer for the key name.";
  return null;
}
