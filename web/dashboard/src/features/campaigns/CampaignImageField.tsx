import { useRef, useState } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';

const imageLimit = 256 * 1024;
const imageSideLimit = 1600;

function readImage(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = reject;
    reader.onload = () => resolve(String(reader.result).split(',')[1] ?? '');
    reader.readAsDataURL(file);
  });
}

type CampaignImageFieldProps = {
  image?: string;
  onChange: (image: string) => void;
  onPending: (pending: boolean) => void;
  disabled: boolean;
};

export function CampaignImageField({
  image,
  onChange,
  onPending,
  disabled,
}: CampaignImageFieldProps) {
  const input = useRef<HTMLInputElement>(null);
  const picker = useRef<HTMLButtonElement>(null);
  const [name, setName] = useState('');
  const [error, setError] = useState('');
  const [pending, setPending] = useState(false);

  async function choose(file: File) {
    setError('');
    if (!['image/jpeg', 'image/png'].includes(file.type)) {
      setError('Choose a JPG or PNG image.');
      return;
    }
    if (file.size > imageLimit) {
      setError('This image is larger than 256 KB. Choose a smaller file.');
      return;
    }

    setPending(true);
    onPending(true);
    try {
      const bitmap = await createImageBitmap(file);
      const tooLarge = bitmap.width > imageSideLimit || bitmap.height > imageSideLimit;
      bitmap.close();
      if (tooLarge) {
        setError('Resize the image to 1600 pixels per side or less, then try again.');
        return;
      }
      const value = await readImage(file);
      if (!value) throw new Error('Image is empty');
      setName(file.name);
      onChange(value);
    } catch {
      setError('This image could not be opened. Try another JPG or PNG.');
    } finally {
      setPending(false);
      onPending(false);
    }
  }

  return (
    <VStack gap={2}>
      <Text>Notification image (optional)</Text>
      <Text color="secondary">
        JPG or PNG, up to 256 KB and 1600 pixels per side. Android only.
      </Text>
      <input
        ref={input}
        type="file"
        accept="image/jpeg,image/png"
        hidden
        onChange={(event) => {
          const file = event.currentTarget.files?.[0];
          event.currentTarget.value = '';
          if (file) void choose(file);
        }}
      />
      <HStack gap={2} wrap="wrap">
        <Button
          ref={picker}
          type="button"
          variant="secondary"
          label={image ? 'Replace image' : 'Choose image'}
          isDisabled={disabled || pending}
          onClick={() => input.current?.click()}
        />
        {image && (
          <Button
            type="button"
            variant="ghost"
            label="Remove image"
            isDisabled={disabled || pending}
            onClick={() => {
              setError('');
              setName('');
              onChange('');
              picker.current?.focus();
            }}
          />
        )}
      </HStack>
      {pending && <Text role="status">Checking image…</Text>}
      {image && !pending && <Text role="status">{name || 'Image attached'}</Text>}
      {error && <Text role="alert">{error}</Text>}
    </VStack>
  );
}
