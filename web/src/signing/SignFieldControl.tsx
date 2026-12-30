import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { normalizePhone } from "../validate";
import { isCompanyParty, isMarkType, validateSignField } from "./fieldValidation";
import { SlotDisplay } from "./sanitizeHtml";
import { forgetDateKeyboardEdit, noteDateKeyDown } from "./dateSave";
import { MarkKind, SignAppliedMark, SignField, SignFieldValue } from "./types";

export type FieldSaveState = "idle" | "saving" | "saved" | "error";

function splitPhoneValue(raw: string): { cc: string; local: string } {
  const trimmed = (raw || "").trim();
  if (!trimmed) return { cc: "+27", local: "" };
  if (trimmed.startsWith("+27")) {
    return { cc: "+27", local: trimmed.slice(3).trim() };
  }
  const m = trimmed.match(/^(\+\d{1,4})\s*(.*)$/);
  if (m) return { cc: m[1], local: m[2] };
  return { cc: "+27", local: trimmed };
}

function fieldHint(field: SignField): string {
  switch (field.type) {
    case "idpassport":
      return "13-digit SA ID number or passport number (6 to 15 letters and numbers)";
    case "phone":
      return "Defaults to +27 (South Africa). Leading 0 is removed automatically.";
    case "email":
      return "Format: name@example.co.za";
    case "date":
      return "Choose a date from the calendar.";
    case "fullname":
      return "Enter your first name and surname.";
    default:
      return "";
  }
}

function AutoWrapField({
  id,
  className,
  ariaLabel,
  placeholder,
  title,
  value,
  disabled,
  maxLength,
  invalid,
  describedBy,
  multiline,
  inputMode,
  autoComplete,
  onChange,
  onBlur,
}: {
  id: string;
  className: string;
  ariaLabel: string;
  placeholder: string;
  title: string;
  value: string;
  disabled: boolean;
  maxLength?: number;
  invalid: boolean;
  describedBy?: string;
  multiline: boolean;
  inputMode?: "email" | "text" | "decimal";
  autoComplete?: string;
  onChange: (next: string) => void;
  onBlur: () => void;
}) {
  const ref = useRef<HTMLTextAreaElement | null>(null);

  const resize = () => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "0px";
    el.style.height = Math.max(44, el.scrollHeight + 2) + "px";
  };

  useLayoutEffect(resize, [value]);
  useEffect(() => {
    window.addEventListener("resize", resize);
    return () => window.removeEventListener("resize", resize);
  }, []);

  const chCount = Math.max((value || "").length, (placeholder || "").length, 14) + 3;
  const inlineWidthStyle = multiline
    ? undefined
    : { width: `min(max(150px, ${chCount}ch), 100%)` };

  return (
    <textarea
      ref={ref}
      id={id}
      rows={multiline ? 3 : 1}
      wrap="soft"
      style={inlineWidthStyle}
      className={className}
      aria-label={ariaLabel}
      placeholder={placeholder}
      title={title}
      value={value}
      disabled={disabled}
      maxLength={maxLength}
      inputMode={inputMode}
      enterKeyHint={multiline ? "enter" : "next"}
      autoComplete={autoComplete}
      aria-invalid={invalid ? "true" : undefined}
      aria-describedby={describedBy}
      onKeyDown={(e) => {
        if (!multiline && e.key === "Enter") {
          e.preventDefault();
          e.currentTarget.blur();
        }
      }}
      onChange={(e) => {
        const raw = e.target.value;
        onChange(multiline ? raw : raw.replace(/[\r\n]+/g, " "));
      }}
      onBlur={onBlur}
    />
  );
}


const OTHER_MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

// Show another signer saved value the way the PDF prints it.
function otherSignerDisplay(field: SignField, raw: string): string {
  const v = raw.trim();
  if (!v) return v;
  if (field.type === "checkbox") {
    return ["true", "yes", "1", "checked", "on"].includes(v.toLowerCase()) ? "[X] Yes" : "[ ] " + v;
  }
  if (field.type === "date") {
    const m = /^(\d{4})[-/](\d{2})[-/](\d{2})$/.exec(v);
    if (m) {
      const mo = Number(m[2]);
      if (mo >= 1 && mo <= 12) return String(Number(m[3])) + " " + OTHER_MONTHS[mo - 1] + " " + m[1];
    }
  }
  return v;
}

export function SignFieldControl({
  field,
  domId: customDomId,
  display = "block",
  fieldValue,
  appliedMark,
  saveState,
  saveError,
  forceShowError,
  businessName,
  disabled,
  otherSignerLabel,
  maskedForPrivacy,
  onChangeValue,
  onCommitValue,
  onOpenMark,
}: {
  field: SignField;
  domId?: string;
  display?: SlotDisplay;
  fieldValue?: SignFieldValue;
  appliedMark?: SignAppliedMark;
  saveState: FieldSaveState;
  saveError?: string;
  forceShowError: boolean;
  businessName: string;
  disabled: boolean;
  otherSignerLabel?: string;
  maskedForPrivacy?: boolean;
  onChangeValue: (fieldId: string, value: string) => void;
  onCommitValue: (field: SignField, value: string) => void;
  onOpenMark: (field: SignField, kind: MarkKind) => void;
}) {
  const [touched, setTouched] = useState(false);
  const rawVal = fieldValue?.value || "";
  const [phoneParts, setPhoneParts] = useState(() => splitPhoneValue(rawVal));

  useEffect(() => {
    if (field.type === "phone") {
      setPhoneParts(splitPhoneValue(rawVal));
    }
  }, [field.type, rawVal]);

  const domId = customDomId || "sign-field-" + field.id;
  const hintId = domId + "-hint";
  const errId = domId + "-err";
  const isCompany = isCompanyParty(field.party) || Boolean(fieldValue?.locked);

  // =========================================================================
  // INLINE MODE (inside a sentence, list item, or table cell)
  // =========================================================================
  if (display === "inline") {
    // Company or locked value inside a sentence or table cell: plain text
    if (isCompany) {
      const displayVal = rawVal.trim();
      return (
        <span className="sp-inline-company" id={domId} title={field.label + " (" + businessName + ")"}>
          {displayVal || "[" + field.label + "]"}
        </span>
      );
    }

    // Another client's field inside a sentence or table cell: read-only
    if (otherSignerLabel) {
      if (isMarkType(field.type)) {
        return (
          <span className="sp-inline-company" id={domId} title={field.label + " (" + otherSignerLabel + ")"}>
            {appliedMark?.imagePng ? (
              <img
                src={appliedMark.imagePng}
                alt={field.label + " signed by " + otherSignerLabel}
                className={"sp-inline-mark-img" + (field.type === "initials" ? " is-initials" : "")}
              />
            ) : appliedMark ? (
              (field.type === "initials" ? "Initialled by " : "Signed by ") + otherSignerLabel
            ) : (
              "Waiting for " + otherSignerLabel
            )}
          </span>
        );
      }
      const displayVal = rawVal.trim();
      const privacyTitle = maskedForPrivacy
        ? field.label + " (" + otherSignerLabel + ", hidden for privacy until everyone has signed)"
        : field.label + " (" + otherSignerLabel + ")";
      return (
        <span className="sp-inline-company" id={domId} title={privacyTitle}>
          {otherSignerDisplay(field, displayVal) || "Waiting for " + otherSignerLabel}
        </span>
      );
    }

    // Inline Signature or Initials button -> shows applied mark image
    if (isMarkType(field.type)) {
      const kind: MarkKind = field.type === "initials" ? "initials" : "signature";
      const kindWord = kind === "initials" ? "initials" : "signature";
      const showMissing = forceShowError && !appliedMark;

      return (
        <span className={"sp-inline-wrap" + (showMissing ? " is-error" : "")} id={domId}>
          <button
            type="button"
            className={
              "sp-inline-mark-btn" +
              (kind === "initials" ? " is-initials" : "") +
              (appliedMark ? " has-mark" : "")
            }
            aria-label={
              appliedMark
                ? field.label + ": " + kindWord + " applied. Tap to change."
                : field.label + ": tap to add " + kindWord + " (required)"
            }
            aria-describedby={showMissing ? errId : undefined}
            disabled={disabled}
            onClick={() => onOpenMark(field, kind)}
          >
            {appliedMark ? (
              appliedMark.imagePng ? (
                <img
                  src={appliedMark.imagePng}
                  alt={field.label}
                  className={"sp-inline-mark-img" + (kind === "initials" ? " is-initials" : "")}
                />
              ) : (
                <span className="sp-inline-mark-done">
                  {kind === "initials" ? "Initialled" : "Signed"}
                </span>
              )
            ) : (
              <span>
                {kind === "initials" ? "Initial here" : "Sign here"}{" "}
                <span className="sp-req" aria-hidden="true">*</span>
              </span>
            )}
          </button>
          {showMissing && (
            <span id={errId} className="sp-inline-field-err" role="alert">
              Add your {kindWord}
            </span>
          )}
        </span>
      );
    }

    // Inline interactive client field
    const required = field.required !== false;
    const validationErr = validateSignField(field, rawVal);
    const showValidationErr = Boolean((touched || forceShowError) && validationErr);
    const activeErr = saveError || (showValidationErr ? validationErr : null);
    const isSaved = saveState === "saved" && !activeErr && rawVal.trim() !== "";
    const inlineStatusEl = (
      <span
        className={
          "sp-inline-status" +
          (saveState === "saving" ? " is-saving" : isSaved ? " is-saved" : "")
        }
        role="status"
        aria-live="polite"
      >
        {saveState === "saving" ? "Saving..." : isSaved ? "Saved" : ""}
      </span>
    );
    const ariaLabel = field.label + (required ? " (required)" : " (optional)");

    function handleInlineBlur(val: string) {
      setTouched(true);
      onCommitValue(field, val);
    }

    if (field.type === "checkbox") {
      const checked = rawVal === "true" || rawVal === "yes" || rawVal === "1";
      return (
        <span className={"sp-inline-wrap" + (activeErr ? " is-error" : "")} id={domId}>
          <label className={"sp-inline-check" + (checked ? " is-checked" : "")}>
            <input
              type="checkbox"
              checked={checked}
              disabled={disabled}
              aria-label={ariaLabel}
              aria-invalid={activeErr ? "true" : undefined}
              aria-describedby={activeErr ? errId : undefined}
              onChange={(e) => {
                const next = e.target.checked ? "true" : "";
                setTouched(true);
                onChangeValue(field.id, next);
                onCommitValue(field, next);
              }}
            />
            <span>
              {field.label}
              {required && <span className="sp-req" aria-hidden="true"> *</span>}
            </span>
          </label>
          {activeErr && (
            <span id={errId} className="sp-inline-field-err" role="alert">
              {activeErr}
            </span>
          )}
        </span>
      );
    }

    if (field.type === "radio") {
      const options = field.options && field.options.length > 0 ? field.options : ["Yes", "No"];
      return (
        <span className={"sp-inline-wrap sp-inline-radios-wrap" + (activeErr ? " is-error" : "")} id={domId}>
          <span
            className="sp-inline-radios"
            role="radiogroup"
            aria-label={ariaLabel}
            aria-invalid={activeErr ? "true" : undefined}
            aria-describedby={activeErr ? errId : undefined}
          >
            {options.map((opt) => (
              <label key={opt} className={"sp-inline-radio" + (rawVal === opt ? " is-checked" : "")}>
                <input
                  type="radio"
                  name={"sign-radio-" + domId}
                  value={opt}
                  checked={rawVal === opt}
                  disabled={disabled}
                  onChange={() => {
                    setTouched(true);
                    onChangeValue(field.id, opt);
                    onCommitValue(field, opt);
                  }}
                />
                <span>{opt}</span>
              </label>
            ))}
          </span>
          {activeErr && (
            <span id={errId} className="sp-inline-field-err" role="alert">
              {activeErr}
            </span>
          )}
        </span>
      );
    }

    if (field.type === "phone") {
      return (
        <span className={"sp-inline-wrap" + (activeErr ? " is-error" : "")} id={domId}>
          <span className={"sp-inline-phone" + (isSaved ? " is-saved" : "")}>
            <input
              type="text"
              className="sp-inline-input sp-inline-phone-cc"
              aria-label={field.label + " country code"}
              value={phoneParts.cc}
              disabled={disabled}
              onChange={(e) => {
                const cc = e.target.value;
                setPhoneParts((prev) => ({ ...prev, cc }));
                const combined = phoneParts.local.trim() ? normalizePhone(cc, phoneParts.local) : "";
                onChangeValue(field.id, combined);
              }}
              onBlur={() => {
                const combined = phoneParts.local.trim()
                  ? normalizePhone(phoneParts.cc, phoneParts.local)
                  : "";
                handleInlineBlur(combined);
              }}
            />
            <input
              id={domId + "-local"}
              type="tel"
              autoComplete="tel-national"
              className="sp-inline-input sp-inline-phone-local"
              aria-label={ariaLabel}
              placeholder={field.label + (required ? " *" : "")}
              value={phoneParts.local}
              disabled={disabled}
              aria-invalid={activeErr ? "true" : undefined}
              aria-describedby={activeErr ? errId : undefined}
              onChange={(e) => {
                const local = e.target.value;
                setPhoneParts((prev) => ({ ...prev, local }));
                const combined = local.trim() ? normalizePhone(phoneParts.cc, local) : "";
                onChangeValue(field.id, combined);
              }}
              onBlur={() => {
                const combined = phoneParts.local.trim()
                  ? normalizePhone(phoneParts.cc, phoneParts.local)
                  : "";
                handleInlineBlur(combined);
              }}
            />
          </span>
          {activeErr && (
            <span id={errId} className="sp-inline-field-err" role="alert">
              {activeErr}
            </span>
          )}
        </span>
      );
    }

    if (field.type === "dropdown") {
      return (
        <span className={"sp-inline-wrap" + (activeErr ? " is-error" : "")} id={domId}>
          <select
            id={domId + "-input"}
            className={"sp-inline-input" + (isSaved ? " is-saved" : "")}
            aria-label={ariaLabel}
            value={rawVal}
            disabled={disabled}
            aria-invalid={activeErr ? "true" : undefined}
            aria-describedby={activeErr ? errId : undefined}
            onChange={(e) => {
              const next = e.target.value;
              setTouched(true);
              onChangeValue(field.id, next);
              onCommitValue(field, next);
            }}
          >
            <option value="">{field.label}{required ? " *" : ""}</option>
            {(field.options || []).map((opt) => (
              <option key={opt} value={opt}>
                {opt}
              </option>
            ))}
          </select>
          {activeErr && (
            <span id={errId} className="sp-inline-field-err" role="alert">
              {activeErr}
            </span>
          )}
        </span>
      );
    }

    if (
      field.type === "multiline" ||
      field.type === "location" ||
      field.type === "email" ||
      field.type === "fullname" ||
      field.type === "short" ||
      field.type === "idpassport"
    ) {
      const isMulti = field.type === "multiline";
      const fullLineInProse = isMulti || field.type === "location";
      return (
        <span
          className={
            "sp-inline-wrap" +
            (fullLineInProse ? " sp-inline-wrap-grow" : "") +
            (activeErr ? " is-error" : "")
          }
          id={domId}
        >
          <AutoWrapField
            id={domId + "-input"}
            className={
              "sp-inline-input sp-inline-textarea" +
              (isMulti ? "" : " sp-inline-single-wrap") +
              (fullLineInProse ? " sp-inline-full-width" : " sp-inline-compact-wrap") +
              (isSaved ? " is-saved" : "")
            }
            ariaLabel={ariaLabel}
            placeholder={field.label + (required ? " *" : "")}
            title={fieldHint(field) || field.label}
            value={rawVal}
            disabled={disabled}
            maxLength={field.maxLength && field.maxLength > 0 ? field.maxLength : undefined}
            invalid={Boolean(activeErr)}
            describedBy={activeErr ? errId : undefined}
            multiline={isMulti}
            inputMode={field.type === "email" ? "email" : "text"}
            autoComplete={
              field.type === "fullname"
                ? "name"
                : field.type === "email"
                  ? "email"
                  : field.type === "location"
                    ? "street-address"
                    : undefined
            }
            onChange={(next) => onChangeValue(field.id, next)}
            onBlur={() => handleInlineBlur(rawVal)}
          />
          {inlineStatusEl}
          {activeErr && (
            <span id={errId} className="sp-inline-field-err" role="alert">
              {activeErr}
            </span>
          )}
        </span>
      );
    }

    return (
      <span className={"sp-inline-wrap" + (activeErr ? " is-error" : "")} id={domId}>
        <input
          id={domId + "-input"}
          className={
            "sp-inline-input" +
            (isSaved ? " is-saved" : "") +
            (field.type === "date" ? " sp-inline-date" : "")
          }
          type={
            field.type === "email"
              ? "email"
              : field.type === "date"
                ? "date"
                : "text"
          }
          inputMode={field.type === "number" ? "decimal" : undefined}
          autoComplete={
            field.type === "fullname"
              ? "name"
              : field.type === "email"
                ? "email"
                : field.type === "location"
                  ? "street-address"
                  : undefined
          }
          aria-label={ariaLabel}
          placeholder={field.label + (required ? " *" : "")}
          title={fieldHint(field) || field.label}
          value={rawVal}
          disabled={disabled || (field.type === "date" && Boolean(field.autoFillSigningDate))}
          maxLength={field.maxLength && field.maxLength > 0 ? field.maxLength : undefined}
          aria-invalid={activeErr ? "true" : undefined}
          aria-describedby={activeErr ? errId : undefined}
          onChange={(e) => {
            const next = e.target.value;
            onChangeValue(field.id, next);
            // Dates are saved by the signing page: typed dates after typing
            // stops, and dates chosen with the picker once the signer leaves
            // the box, so a half-typed date or a month still being browsed is
            // never saved.
          }}
          onKeyDown={
            field.type === "date"
              ? (e) => noteDateKeyDown(field.id, e)
              : undefined
          }
          onBlur={(e) => {
            if (field.type === "date") forgetDateKeyboardEdit(field.id);
            handleInlineBlur(e.target.value);
          }}
        />
        {inlineStatusEl}
        {activeErr && (
          <span id={errId} className="sp-inline-field-err" role="alert">
            {activeErr}
          </span>
        )}
      </span>
    );
  }

  // =========================================================================
  // BLOCK MODE (standalone / adjacent tokens or unplaced fields section)
  // =========================================================================

  // Another client's field (read-only)
  if (!isCompany && otherSignerLabel) {
    const displayVal = rawVal.trim();
    return (
      <div className="sp-field sp-field-readonly" id={domId}>
        <div className="sp-field-top">
          <span className="sp-field-label">{field.label}</span>
          <span className="sp-chip-readonly">{otherSignerLabel} (read-only)</span>
        </div>
        <div className="sp-readonly-box">
          {isMarkType(field.type) ? (
            appliedMark?.imagePng ? (
              <img
                src={appliedMark.imagePng}
                alt={field.label + " signed by " + otherSignerLabel}
                style={{ maxHeight: 48, maxWidth: "100%" }}
              />
            ) : (
              <span className="sp-readonly-muted">
                {appliedMark
                  ? (field.type === "initials" ? "Initialled by " : "Signed by ") + otherSignerLabel
                  : "Waiting for " + otherSignerLabel}
              </span>
            )
          ) : displayVal ? (
            <span>
              {otherSignerDisplay(field, displayVal)}
              {maskedForPrivacy && (
                <span className="sp-readonly-muted" style={{ marginLeft: 8, fontSize: 12 }}>
                  (Hidden for privacy until everyone has signed)
                </span>
              )}
            </span>
          ) : (
            <span className="sp-readonly-muted">Waiting for {otherSignerLabel}</span>
          )}
        </div>
      </div>
    );
  }

  // Company / locked read-only field
  if (isCompany) {
    const displayVal = rawVal.trim();
    return (
      <div className="sp-field sp-field-readonly" id={domId}>
        <div className="sp-field-top">
          <span className="sp-field-label">{field.label}</span>
          <span className="sp-chip-readonly">{businessName} (read-only)</span>
        </div>
        <div className="sp-readonly-box">
          {isMarkType(field.type) ? (
            <span className="sp-readonly-muted">
              {displayVal || "Completed by " + businessName}
            </span>
          ) : displayVal ? (
            <span>{displayVal}</span>
          ) : (
            <span className="sp-readonly-muted">To be completed by {businessName}</span>
          )}
        </div>
      </div>
    );
  }

  // Signature or Initials box
  if (isMarkType(field.type)) {
    const kind: MarkKind = field.type === "initials" ? "initials" : "signature";
    const kindWord = kind === "initials" ? "initials" : "signature";
    const showMissing = forceShowError && !appliedMark;

    return (
      <div
        className={
          "sp-field sp-mark-field" +
          (appliedMark ? " is-done" : "") +
          (showMissing ? " is-error" : "")
        }
        id={domId}
      >
        <div className="sp-field-top">
          <span className="sp-field-label">
            {field.label} <span className="sp-req" aria-hidden="true">*</span>
            <span className="sr-only"> (required)</span>
          </span>
          {appliedMark ? (
            <span className="sp-chip-done">
              {kind === "initials" ? "Initialled" : "Signed"} ({appliedMark.method})
            </span>
          ) : (
            <span className="sp-chip-todo">Required</span>
          )}
        </div>

        <button
          type="button"
          className={
            "sp-mark-box" +
            (kind === "initials" ? " is-initials" : "") +
            (appliedMark ? " has-mark" : "")
          }
          onClick={() => onOpenMark(field, kind)}
          disabled={disabled}
          aria-describedby={showMissing ? errId : undefined}
        >
          {appliedMark ? (
            <span className="sp-mark-applied-wrap">
              {appliedMark.imagePng ? (
                <img
                  src={appliedMark.imagePng}
                  alt={"Applied " + kindWord + " for " + field.label}
                  className={"sp-mark-img" + (kind === "initials" ? " is-initials" : "")}
                />
              ) : (
                <span className="sp-mark-text-fallback">
                  {kind === "initials" ? "Initials applied" : "Signature applied"} ({appliedMark.method})
                </span>
              )}
              <span className="sp-mark-change-hint">Tap to change</span>
            </span>
          ) : (
            <span className="sp-mark-empty-cta">
              <span className="sp-mark-cta-title">Tap to add your {kindWord}</span>
              <span className="sp-mark-cta-sub">Draw, upload a picture, or type</span>
            </span>
          )}
        </button>

        {showMissing && (
          <div id={errId} className="sp-paper-error" role="alert">
            Please add your {kindWord} here before submitting.
          </div>
        )}
      </div>
    );
  }

  // Interactive client input field
  const required = field.required !== false;
  const validationErr = validateSignField(field, rawVal);
  const showValidationErr = Boolean((touched || forceShowError) && validationErr);
  const activeErr = saveError || (showValidationErr ? validationErr : null);
  const hint = fieldHint(field);
  const describedBy = [hint ? hintId : "", activeErr ? errId : ""].filter(Boolean).join(" ") || undefined;

  function handleBlur(val: string) {
    setTouched(true);
    onCommitValue(field, val);
  }

  const statusChip = (
    <span role="status" aria-live="polite">
      {saveState === "saving" ? (
        <span className="sp-chip-saving">Saving...</span>
      ) : saveState === "error" ? (
        <span className="sp-chip-err">Not saved</span>
      ) : saveState === "saved" && !activeErr && rawVal.trim() !== "" ? (
        <span className="sp-chip-done">Saved</span>
      ) : required ? (
        <span className="sp-chip-todo">Required</span>
      ) : (
        <span className="sp-chip-readonly">Optional</span>
      )}
    </span>
  );

  // Checkbox field
  if (field.type === "checkbox") {
    const checked = rawVal === "true" || rawVal === "yes" || rawVal === "1";
    return (
      <div className={"sp-field" + (activeErr ? " is-error" : "")} id={domId}>
        <label className="sp-paper-check">
          <input
            type="checkbox"
            checked={checked}
            disabled={disabled}
            aria-invalid={activeErr ? "true" : undefined}
            aria-describedby={describedBy}
            onChange={(e) => {
              const next = e.target.checked ? "true" : "";
              setTouched(true);
              onChangeValue(field.id, next);
              onCommitValue(field, next);
            }}
          />
          <span className="sp-paper-check-text">
            {field.label}
            {required && (
              <>
                {" "}
                <span className="sp-req" aria-hidden="true">*</span>
                <span className="sr-only"> (required)</span>
              </>
            )}
          </span>
        </label>
        {activeErr && (
          <div id={errId} className="sp-paper-error" role="alert">
            {activeErr}
          </div>
        )}
      </div>
    );
  }

  // Radio field
  if (field.type === "radio") {
    const options = field.options && field.options.length > 0 ? field.options : ["Yes", "No"];
    return (
      <fieldset className={"sp-field sp-paper-fieldset" + (activeErr ? " is-error" : "")} id={domId}>
        <div className="sp-field-top">
          <legend className="sp-field-label">
            {field.label}
            {required && (
              <>
                {" "}
                <span className="sp-req" aria-hidden="true">*</span>
                <span className="sr-only"> (required)</span>
              </>
            )}
          </legend>
          {statusChip}
        </div>
        <div className="sp-radio-list" role="radiogroup" aria-invalid={activeErr ? "true" : undefined}>
          {options.map((opt) => (
            <label key={opt} className={"sp-radio-row" + (rawVal === opt ? " is-checked" : "")}>
              <input
                type="radio"
                name={"sign-radio-" + domId}
                value={opt}
                checked={rawVal === opt}
                disabled={disabled}
                onChange={() => {
                  setTouched(true);
                  onChangeValue(field.id, opt);
                  onCommitValue(field, opt);
                }}
              />
              <span>{opt}</span>
            </label>
          ))}
        </div>
        {activeErr && (
          <div id={errId} className="sp-paper-error" role="alert">
            {activeErr}
          </div>
        )}
      </fieldset>
    );
  }

  // Phone field (+27 default + local number)
  if (field.type === "phone") {
    return (
      <div className={"sp-field" + (activeErr ? " is-error" : "")} id={domId}>
        <div className="sp-field-top">
          <label className="sp-field-label" htmlFor={domId + "-local"}>
            {field.label}
            {required && (
              <>
                {" "}
                <span className="sp-req" aria-hidden="true">*</span>
                <span className="sr-only"> (required)</span>
              </>
            )}
          </label>
          {statusChip}
        </div>
        {hint && (
          <div id={hintId} className="sp-paper-hint">
            {hint}
          </div>
        )}
        <div className="sp-phone-grid">
          <input
            type="text"
            className="sp-paper-input sp-phone-cc"
            aria-label={field.label + " country code"}
            value={phoneParts.cc}
            disabled={disabled}
            onChange={(e) => {
              const cc = e.target.value;
              setPhoneParts((prev) => ({ ...prev, cc }));
              const combined = phoneParts.local.trim() ? normalizePhone(cc, phoneParts.local) : "";
              onChangeValue(field.id, combined);
            }}
            onBlur={() => {
              const combined = phoneParts.local.trim()
                ? normalizePhone(phoneParts.cc, phoneParts.local)
                : "";
              handleBlur(combined);
            }}
          />
          <input
            id={domId + "-local"}
            type="tel"
            autoComplete="tel-national"
            className="sp-paper-input"
            placeholder="82 123 4567"
            value={phoneParts.local}
            disabled={disabled}
            aria-invalid={activeErr ? "true" : undefined}
            aria-describedby={describedBy}
            onChange={(e) => {
              const local = e.target.value;
              setPhoneParts((prev) => ({ ...prev, local }));
              const combined = local.trim() ? normalizePhone(phoneParts.cc, local) : "";
              onChangeValue(field.id, combined);
            }}
            onBlur={() => {
              const combined = phoneParts.local.trim()
                ? normalizePhone(phoneParts.cc, phoneParts.local)
                : "";
              handleBlur(combined);
            }}
          />
        </div>
        {activeErr && (
          <div id={errId} className="sp-paper-error" role="alert">
            {activeErr}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className={"sp-field" + (activeErr ? " is-error" : "")} id={domId}>
      <div className="sp-field-top">
        <label className="sp-field-label" htmlFor={domId + "-input"}>
          {field.label}
          {required && (
            <>
              {" "}
              <span className="sp-req" aria-hidden="true">*</span>
              <span className="sr-only"> (required)</span>
            </>
          )}
        </label>
        {statusChip}
      </div>

      {hint && (
        <div id={hintId} className="sp-paper-hint">
          {hint}
        </div>
      )}

      {field.type === "multiline" ? (
        <textarea
          id={domId + "-input"}
          className="sp-paper-input sp-paper-textarea"
          value={rawVal}
          disabled={disabled}
          maxLength={field.maxLength && field.maxLength > 0 ? field.maxLength : undefined}
          aria-invalid={activeErr ? "true" : undefined}
          aria-describedby={describedBy}
          onChange={(e) => {
            const next = e.target.value;
            onChangeValue(field.id, next);
            // Dates are saved by the signing page once the signer leaves the box
            // or stops typing, so a half-typed date is never saved.
          }}
          onBlur={(e) => handleBlur(e.target.value)}
        />
      ) : field.type === "dropdown" ? (
        <select
          id={domId + "-input"}
          className="sp-paper-input"
          value={rawVal}
          disabled={disabled}
          aria-invalid={activeErr ? "true" : undefined}
          aria-describedby={describedBy}
          onChange={(e) => {
            const next = e.target.value;
            setTouched(true);
            onChangeValue(field.id, next);
            onCommitValue(field, next);
          }}
        >
          <option value="">Choose an option...</option>
          {(field.options || []).map((opt) => (
            <option key={opt} value={opt}>
              {opt}
            </option>
          ))}
        </select>
      ) : (
        <input
          id={domId + "-input"}
          className="sp-paper-input"
          type={
            field.type === "email"
              ? "email"
              : field.type === "date"
                ? "date"
                : "text"
          }
          inputMode={field.type === "number" ? "decimal" : undefined}
          autoComplete={
            field.type === "fullname"
              ? "name"
              : field.type === "email"
                ? "email"
                : field.type === "location"
                  ? "street-address"
                  : undefined
          }
          placeholder={
            field.type === "idpassport"
              ? "e.g. 9001015009086 or A01234567"
              : field.type === "email"
                ? "name@example.co.za"
                : field.type === "location"
                  ? "e.g. 14 Rivonia Road, Sandton, Johannesburg"
                  : field.type === "fullname"
                    ? "e.g. Thabo Mokoena"
                    : ""
          }
          value={rawVal}
          disabled={disabled || (field.type === "date" && Boolean(field.autoFillSigningDate))}
          maxLength={field.maxLength && field.maxLength > 0 ? field.maxLength : undefined}
          aria-invalid={activeErr ? "true" : undefined}
          aria-describedby={describedBy}
          onChange={(e) => onChangeValue(field.id, e.target.value)}
          onKeyDown={
            field.type === "date"
              ? (e) => noteDateKeyDown(field.id, e)
              : undefined
          }
          onBlur={(e) => {
            if (field.type === "date") forgetDateKeyboardEdit(field.id);
            handleBlur(e.target.value);
          }}
        />
      )}

      {Boolean(field.maxLength && field.maxLength > 0 && rawVal.length > field.maxLength * 0.75) && (
        <div className="sp-paper-counter">
          {rawVal.length} / {field.maxLength} characters
        </div>
      )}

      {activeErr && (
        <div id={errId} className="sp-paper-error" role="alert">
          {activeErr}
        </div>
      )}
    </div>
  );
}
