export function hasHTMLOrControlChars(val: string): boolean {
  for (let i = 0; i < val.length; i++) {
    const code = val.charCodeAt(i);
    if (code < 0x20 || code === 0x7f || val[i] === '<' || val[i] === '>') {
      return true;
    }
  }
  return false;
}

export function validatePasswordInput(
  pw: string,
  minLen = 8,
  disallowColon = false
): string | null {
  if (pw.length < minLen) {
    return `Password must be at least ${minLen} characters.`;
  }
  if (hasHTMLOrControlChars(pw)) {
    return 'Password must not contain <, >, or control characters.';
  }
  if (disallowColon && pw.includes(':')) {
    return "Password must not contain ':'.";
  }
  return null;
}

export function validateUsernameInput(username: string, pattern = /^[a-zA-Z0-9._-]{3,32}$/): string | null {
  const trimmed = username.trim();
  if (!pattern.test(trimmed)) {
    return 'Username must be 3-32 characters (letters, numbers, ., _, or -).';
  }
  return null;
}

export function validateSafeFilename(name: string, allowEmpty = false): string | null {
  const trimmed = name.trim();
  if (!trimmed) {
    return allowEmpty ? null : 'Name is required.';
  }
  if (trimmed === '.' || trimmed === '..' || trimmed.includes('..')) {
    return 'Name cannot contain "..".';
  }
  if (!/^[A-Za-z0-9._-]+$/.test(trimmed)) {
    return 'Only letters, numbers, ., _, and - are allowed.';
  }
  return null;
}
