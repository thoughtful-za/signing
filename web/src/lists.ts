import { Template } from "./types";

/** Returns a list, treating null or missing values from the API as an empty list. */
export function asList<T>(value: T[] | null | undefined): T[] {
  return Array.isArray(value) ? value : [];
}

/**
 * The API sends null for empty lists (Go encodes a nil slice as JSON null),
 * so a template saved without fields or titles comes back with null lists.
 * Fill those in so the editor and Title Matcher can read them safely.
 */
export function normalizeTemplate(t: Template): Template {
  return {
    ...t,
    clientCount: typeof t.clientCount === "number" && t.clientCount >= 1 ? t.clientCount : 1,
    clientRoles: asList(t.clientRoles),
    fields: asList(t.fields),
    viewableByTitles: asList(t.viewableByTitles),
    signingTitles: asList(t.signingTitles),
  };
}

export function normalizeTemplates(list: Template[] | null | undefined): Template[] {
  return asList(list).map(normalizeTemplate);
}

export type MatcherViewInput<P, A> = {
  people?: P[] | null;
  templates?: Template[] | null;
  alerts?: A[] | null;
} | null | undefined;

export function normalizeMatcherView<P, A>(view: MatcherViewInput<P, A>): {
  people: P[];
  templates: Template[];
  alerts: A[];
} {
  return {
    people: asList(view?.people),
    templates: normalizeTemplates(view?.templates),
    alerts: asList(view?.alerts),
  };
}
