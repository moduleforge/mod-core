import type { Story } from '@ladle/react';
import { AccountEditor, type AccountData, type AccountEditorProps } from './AccountEditor';

const basePerson: AccountData = {
  email: 'alex@example.com',
  given_name: 'Alex',
  family_name: 'Rivera',
  is_email_verified: true,
  created_at: '2025-11-14T10:22:00Z',
};

async function succeed() {
  await new Promise((r) => setTimeout(r, 300));
}

async function fail() {
  await new Promise((r) => setTimeout(r, 300));
  throw new Error('Account update failed: simulated server error.');
}

export const Default: Story<AccountEditorProps> = (args) => <AccountEditor {...args} />;
Default.args = { initial: basePerson, onSave: succeed, readOnly: false };

export const ReadOnly: Story<AccountEditorProps> = (args) => <AccountEditor {...args} />;
ReadOnly.args = { initial: basePerson, onSave: succeed, readOnly: true };

export const ServerError: Story<AccountEditorProps> = (args) => <AccountEditor {...args} />;
ServerError.args = { initial: basePerson, onSave: fail };

export const NoCreatedAt: Story<AccountEditorProps> = (args) => <AccountEditor {...args} />;
NoCreatedAt.args = { initial: { ...basePerson, created_at: undefined }, onSave: succeed };
