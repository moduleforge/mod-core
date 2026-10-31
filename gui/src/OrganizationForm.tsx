import { Button } from './ui/button';
import { Input } from './ui/input';
import { Label } from './ui/label';
import { FieldError } from './FieldError';
import type { FieldErrorData } from './lib/api-types';

/** Legal forms accepted by `POST /v1/entities/organizations`. */
export const ORGANIZATION_LEGAL_FORMS = [
  'corporation',
  'llc',
  'partnership',
  'nonprofit',
  'public_body',
  'trust',
] as const;

export type OrganizationLegalForm = (typeof ORGANIZATION_LEGAL_FORMS)[number];

/** Field-error detail codes the organization routes return. */
export const ORGANIZATION_ERROR_CODES = {
  legalNameRequired: 'organizations.legal_name_required',
  legalFormInvalid: 'organizations.legal_form_invalid',
} as const;

export interface OrganizationData {
  legal_name: string;
  /** Empty string until the user picks one; the form requires a selection. */
  legal_form: OrganizationLegalForm | '';
  jurisdiction?: string;
  registration_number?: string;
  tax_id?: string;
}

export interface OrganizationFormProps {
  value: OrganizationData;
  onChange: (value: OrganizationData) => void;
  /** Submit handler; the caller posts the value to `/v1/entities/organizations`. */
  onSubmit?: () => void;
  /** Field errors from the API (for example `organizations.legal_name_required`). */
  fieldErrors?: FieldErrorData[];
  isSubmitting?: boolean;
  readOnly?: boolean;
}

export function OrganizationForm({
  value,
  onChange,
  onSubmit,
  fieldErrors = [],
  isSubmitting = false,
  readOnly = false,
}: OrganizationFormProps) {
  function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    onSubmit?.();
  }

  const errorFor = (field: string) => fieldErrors.find((e) => e.field === field);
  const legalNameError = errorFor('legal_name');
  const legalFormError = errorFor('legal_form');

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-4">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="org-legal-name">Legal name</Label>
        <Input
          id="org-legal-name"
          type="text"
          value={value.legal_name}
          onChange={(e) => onChange({ ...value, legal_name: e.target.value })}
          disabled={readOnly}
          required
          aria-invalid={legalNameError ? true : undefined}
          aria-describedby={legalNameError ? 'org-legal-name-error' : undefined}
        />
        <FieldError error={legalNameError} id="org-legal-name-error" />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="org-legal-form">Legal form</Label>
        <select
          id="org-legal-form"
          data-slot="select"
          className="border-input flex h-9 w-full rounded-lg border bg-transparent px-3 py-1 text-base shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive md:text-sm"
          value={value.legal_form}
          onChange={(e) =>
            onChange({ ...value, legal_form: e.target.value as OrganizationData['legal_form'] })
          }
          disabled={readOnly}
          required
          aria-invalid={legalFormError ? true : undefined}
          aria-describedby={legalFormError ? 'org-legal-form-error' : undefined}
        >
          <option value="" disabled>
            Select a legal form
          </option>
          {ORGANIZATION_LEGAL_FORMS.map((form) => (
            <option key={form} value={form}>
              {form}
            </option>
          ))}
        </select>
        <FieldError error={legalFormError} id="org-legal-form-error" />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="org-jurisdiction">Jurisdiction</Label>
        <Input
          id="org-jurisdiction"
          type="text"
          value={value.jurisdiction ?? ''}
          onChange={(e) => onChange({ ...value, jurisdiction: e.target.value || undefined })}
          disabled={readOnly}
          placeholder="e.g. Delaware, USA"
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="org-registration-number">Registration number</Label>
        <Input
          id="org-registration-number"
          type="text"
          value={value.registration_number ?? ''}
          onChange={(e) =>
            onChange({ ...value, registration_number: e.target.value || undefined })
          }
          disabled={readOnly}
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="org-tax-id">Tax ID</Label>
        <Input
          id="org-tax-id"
          type="text"
          value={value.tax_id ?? ''}
          onChange={(e) => onChange({ ...value, tax_id: e.target.value || undefined })}
          disabled={readOnly}
          autoComplete="off"
        />
      </div>
      {!readOnly && onSubmit && (
        <div className="flex justify-end">
          <Button type="submit" disabled={isSubmitting}>
            {isSubmitting ? 'Saving...' : 'Save changes'}
          </Button>
        </div>
      )}
    </form>
  );
}
