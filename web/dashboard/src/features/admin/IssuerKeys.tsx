import { useState } from 'react';
import { Banner } from '@astryxdesign/core/Banner';
import { Button } from '@astryxdesign/core/Button';
import { Section } from '@astryxdesign/core/Section';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Heading, Text } from '@astryxdesign/core/Text';

type PublicKeys = {
  app_id: string;
  verification_key: string;
  origin_key: string;
};

type PrivateKeys = {
  mobileSeedBase64: string;
  originSeedBase64: string;
};

async function generatePair() {
  const { privateKey, publicKey } = await crypto.subtle.generateKey('Ed25519', true, [
    'sign',
    'verify',
  ]);
  const [privateJwk, publicBytes] = await Promise.all([
    crypto.subtle.exportKey('jwk', privateKey),
    crypto.subtle.exportKey('raw', publicKey),
  ]);
  if (!privateJwk.d) throw new Error('Missing Ed25519 seed');
  const seed = atob(privateJwk.d.replaceAll('-', '+').replaceAll('_', '/'));
  return { seed: btoa(seed), publicKey: btoa(String.fromCharCode(...new Uint8Array(publicBytes))) };
}

function downloadJSON(filename: string, value: PublicKeys | PrivateKeys) {
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(value, null, 2) + '\n'], { type: 'application/json' }),
  );
  const link = document.createElement('a');
  link.download = filename;
  link.href = url;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export default function IssuerKeys({ applicationID }: { applicationID: string }) {
  const [keys, setKeys] = useState<{ public: PublicKeys; private?: PrivateKeys }>();
  const [generating, setGenerating] = useState(false);
  const [error, setError] = useState(false);

  async function generate() {
    setGenerating(true);
    setError(false);
    try {
      const [mobile, origin] = await Promise.all([generatePair(), generatePair()]);
      setKeys({
        public: {
          app_id: applicationID,
          verification_key: mobile.publicKey,
          origin_key: origin.publicKey,
        },
        private: { mobileSeedBase64: mobile.seed, originSeedBase64: origin.seed },
      });
    } catch {
      setError(true);
    } finally {
      setGenerating(false);
    }
  }

  function downloadPrivateKeys() {
    if (!keys?.private) return;
    downloadJSON(`hello-${applicationID}-laravel-private.json`, keys.private);
    setKeys({ public: keys.public });
  }

  return (
    <Section padding={6} dividers={['bottom']}>
      <VStack gap={4}>
        <Heading level={2}>Mobile issuer keys</Heading>
        <Text color="secondary">
          Generate signing keys in this browser for the staging login server. Private keys can be
          downloaded once. Transfer them through your secret store and delete the local file.
          Download the public keys for the Hello operator to activate.
        </Text>
        {error && (
          <Banner
            status="error"
            role="alert"
            title="Could not generate keys"
            description="Open the dashboard over HTTPS in a browser that supports Ed25519 and try again."
          />
        )}
        <HStack gap={2} wrap="wrap" justify="start">
          {keys ? (
            <>
              <Button
                label="Download Laravel private keys"
                isDisabled={!keys.private}
                onClick={downloadPrivateKeys}
              />
              <Button
                label="Download Hello public keys"
                onClick={() => downloadJSON(`hello-${applicationID}-public.json`, keys.public)}
              />
              <Button label="Clear generated keys" onClick={() => setKeys(undefined)} />
            </>
          ) : (
            <Button
              label="Generate issuer keys"
              isDisabled={generating}
              isLoading={generating}
              onClick={() => void generate()}
            />
          )}
        </HStack>
        {keys && !keys.private && (
          <Text role="status">Private download requested. Keep the file in your secret store.</Text>
        )}
      </VStack>
    </Section>
  );
}
