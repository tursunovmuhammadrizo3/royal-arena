import { Injectable, computed, signal } from '@angular/core';
import { Address, beginCell } from '@ton/core';
import { THEME, TonConnectUI, Wallet } from '@tonconnect/ui';
import { tonToNanoString } from './money';

const TESTNET_CHAIN_ID = '-3';

export function toUserFriendlyTonAddress(raw: string, testOnly = false): string {
  const trimmed = raw.trim();
  if (!trimmed) {
    return '';
  }
  try {
    return Address.parse(trimmed).toString({
      urlSafe: true,
      bounceable: false,
      testOnly,
    });
  } catch {
    return trimmed;
  }
}

export function shortenMiddle(value: string, head = 4, tail = 4): string {
  const trimmed = value.trim();
  if (!trimmed || trimmed.length <= head + tail + 3) {
    return trimmed;
  }
  return `${trimmed.slice(0, head)}...${trimmed.slice(-tail)}`;
}

export function isValidTonAddress(raw: string): boolean {
  const trimmed = raw.trim();
  if (!trimmed || trimmed.length > 128) {
    return false;
  }
  return Address.isFriendly(trimmed) || Address.isRaw(trimmed);
}

@Injectable({ providedIn: 'root' })
export class TonConnectService {
  private instance: TonConnectUI | null = null;
  private statusUnsubscribe: (() => void) | null = null;

  readonly connectedAddress = signal<string | null>(null);
  readonly walletAppName = signal<string | null>(null);
  readonly walletChain = signal<string | null>(null);

  readonly isConnected = computed(() => Boolean(this.connectedAddress()));
  readonly isTestnet = computed(() => this.walletChain() === TESTNET_CHAIN_ID);
  readonly friendlyAddress = computed(() => {
    const raw = this.connectedAddress();
    if (!raw) {
      return '';
    }
    return toUserFriendlyTonAddress(raw, this.isTestnet());
  });
  readonly shortAddress = computed(() => {
    const addr = this.friendlyAddress();
    return addr ? shortenMiddle(addr, 4, 4) : '';
  });

  private ensureClient(): TonConnectUI {
    if (this.instance) {
      return this.instance;
    }
    const manifestUrl =
      typeof window !== 'undefined'
        ? `${window.location.origin}/tonconnect-manifest.json`
        : '/tonconnect-manifest.json';

    const ui = new TonConnectUI({
      manifestUrl,
      uiPreferences: {
        theme: THEME.DARK,
        borderRadius: 'm',
        colorsSet: {
          [THEME.DARK]: {
            accent: '#2AABEE',
            telegramButton: '#2AABEE',
            connectButton: {
              background: '#2AABEE',
              foreground: '#F8FAFC',
            },
            background: {
              primary: '#131A26',
              secondary: '#1A2332',
              segment: '#0B0F17',
              tint: '#212C3F',
              qr: '#F8FAFC',
            },
            text: {
              primary: '#F8FAFC',
              secondary: '#94A3B8',
            },
          },
        },
      },
    });

    this.statusUnsubscribe?.();
    this.statusUnsubscribe = ui.onStatusChange((wallet) => {
      this.syncWallet(wallet);
    });
    this.syncWallet(ui.wallet);
    this.instance = ui;
    return ui;
  }

  init(): void {
    if (typeof window === 'undefined') {
      return;
    }
    this.ensureClient();
  }

  async connect(): Promise<void> {
    const ui = this.ensureClient();
    await ui.openModal();
  }

  async disconnect(): Promise<void> {
    if (!this.instance) {
      return;
    }
    await this.instance.disconnect();
    this.syncWallet(null);
  }

  async sendDeposit(destinationAddress: string, amountTon: string, memo: string): Promise<boolean> {
    const ui = this.ensureClient();
    if (!ui.connected) {
      await ui.openModal();
      return false;
    }
    const nanoAmount = tonToNanoString(amountTon);
    if (!nanoAmount) {
      throw new Error('Miqdor noto‘g‘ri.');
    }

    const bodyBytes = beginCell().storeUint(0, 32).storeStringTail(memo).endCell().toBoc();
    const payload = bytesToBase64(bodyBytes);

    await ui.sendTransaction({
      validUntil: Math.floor(Date.now() / 1000) + 300,
      messages: [
        {
          address: destinationAddress.trim(),
          amount: nanoAmount,
          payload,
        },
      ],
    });
    return true;
  }

  private syncWallet(wallet: Wallet | null): void {
    this.connectedAddress.set(wallet?.account.address ?? null);
    this.walletChain.set(wallet?.account.chain ?? null);
    this.walletAppName.set(wallet?.device.appName ?? null);
  }
}

function bytesToBase64(bytes: Uint8Array): string {
  let binary = '';
  for (const byte of bytes) {
    binary += String.fromCharCode(byte);
  }
  return btoa(binary);
}
