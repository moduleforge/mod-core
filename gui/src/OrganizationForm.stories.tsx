import { useState } from 'react';
import type { Story } from '@ladle/react';
import {
  OrganizationForm,
  type OrganizationData,
  type OrganizationFormProps,
} from './OrganizationForm';

type ControlledArgs = Pick<OrganizationFormProps, 'isSubmitting' | 'readOnly'> & {
  initial: OrganizationData;
  withSubmit: boolean;
};

function Controlled({ initial, withSubmit, isSubmitting, readOnly }: ControlledArgs) {
  const [value, setValue] = useState<OrganizationData>(initial);
  return (
    <OrganizationForm
      value={value}
      onChange={setValue}
      onSubmit={withSubmit ? () => console.log('submit', value) : undefined}
      isSubmitting={isSubmitting}
      readOnly={readOnly}
    />
  );
}

export const Default: Story<ControlledArgs> = (args) => <Controlled {...args} />;
Default.args = {
  initial: { legal_name: 'Acme Corp.', legal_form: 'corporation', jurisdiction: 'Delaware, USA' },
  withSubmit: true,
  isSubmitting: false,
  readOnly: false,
};

export const Empty: Story<ControlledArgs> = (args) => <Controlled {...args} />;
Empty.args = {
  initial: { legal_name: '', legal_form: '' },
  withSubmit: true,
  isSubmitting: false,
  readOnly: false,
};

export const NoJurisdiction: Story<ControlledArgs> = (args) => <Controlled {...args} />;
NoJurisdiction.args = {
  initial: { legal_name: 'Acme Corp.', legal_form: 'llc' },
  withSubmit: true,
  isSubmitting: false,
  readOnly: false,
};

export const ReadOnly: Story<ControlledArgs> = (args) => <Controlled {...args} />;
ReadOnly.args = {
  initial: { legal_name: 'Acme Corp.', legal_form: 'corporation', jurisdiction: 'Delaware, USA' },
  withSubmit: false,
  isSubmitting: false,
  readOnly: true,
};
