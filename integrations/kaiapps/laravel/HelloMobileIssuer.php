<?php

declare(strict_types=1);

namespace App\Services;

use InvalidArgumentException;
use SensitiveParameter;

/**
 * Issues Hello credentials for one configured app after authentication by KAI.
 */
final class HelloMobileIssuer
{
    private const MOBILE_LIFETIME_SECONDS = 600;
    private const ORIGIN_LIFETIME_SECONDS = 90;
    private const ORIGIN_PURPOSE = 'mobile_installation_enrollment';

    private readonly string $mobileSigningKey;
    private readonly string $originSigningKey;

    public function __construct(
        private readonly string $applicationId,
        private readonly string $namespace,
        private readonly string $mobileIssuer,
        private readonly string $mobileAudience,
        private readonly string $mobilePurpose,
        private readonly string $originIssuer,
        private readonly string $originAudience,
        #[SensitiveParameter] string $mobileSeedBase64,
        #[SensitiveParameter] string $originSeedBase64,
    ) {
        if (preg_match('/\A[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\z/', $applicationId) !== 1) {
            throw new InvalidArgumentException('Invalid Hello application ID.');
        }
        foreach ([$namespace, $mobileIssuer, $mobileAudience, $mobilePurpose, $originIssuer, $originAudience] as $value) {
            self::requireIdentityText($value);
        }
        $this->mobileSigningKey = self::signingKey($mobileSeedBase64);
        $this->originSigningKey = self::signingKey($originSeedBase64);
        if (hash_equals($this->mobileSigningKey, $this->originSigningKey)) {
            throw new InvalidArgumentException('Use separate Hello mobile and origin signing keys.');
        }
    }

    /** @return array{token: string} */
    public function issueForAuthenticatedSubject(string $requestedAppId, string $verifiedSubject): array
    {
        return ['token' => $this->mobileToken($requestedAppId, $verifiedSubject, time())];
    }

    /**
     * Call only after KAI has authorized enrollment and verified the origin under the pinned Hello policy.
     *
     * @return array{token: string, origin: string}
     */
    public function issueForVerifiedEnrollment(string $requestedAppId, string $verifiedSubject): array
    {
        $now = time();
        $token = $this->mobileToken($requestedAppId, $verifiedSubject, $now);
        $origin = self::sign([
            'iss' => $this->originIssuer,
            'aud' => $this->originAudience,
            'sub' => $verifiedSubject,
            'iat' => $now,
            'exp' => $now + self::ORIGIN_LIFETIME_SECONDS,
            'jti' => bin2hex(random_bytes(16)),
            'purpose' => self::ORIGIN_PURPOSE,
            'app_id' => $this->applicationId,
            'namespace' => $this->namespace,
            'credential_digest' => self::base64url(hash('sha256', $token, true)),
        ], $this->originSigningKey);

        return ['token' => $token, 'origin' => $origin];
    }

    /** @return array{mobile: string, origin: string} Standard Base64 public keys for Hello. */
    public function verificationKeys(): array
    {
        return [
            'mobile' => base64_encode(sodium_crypto_sign_publickey_from_secretkey($this->mobileSigningKey)),
            'origin' => base64_encode(sodium_crypto_sign_publickey_from_secretkey($this->originSigningKey)),
        ];
    }

    private function mobileToken(string $requestedAppId, string $verifiedSubject, int $now): string
    {
        if ($requestedAppId !== $this->applicationId) {
            throw new InvalidArgumentException('Hello application is outside the configured issuer scope.');
        }
        self::requireIdentityText($verifiedSubject);

        return self::sign([
            'iss' => $this->mobileIssuer,
            'aud' => $this->mobileAudience,
            'sub' => $verifiedSubject,
            'iat' => $now,
            'exp' => $now + self::MOBILE_LIFETIME_SECONDS,
            'jti' => bin2hex(random_bytes(16)),
            'purpose' => $this->mobilePurpose,
        ], $this->mobileSigningKey);
    }

    private static function requireIdentityText(string $value): void
    {
        if ($value === '' || strlen($value) > 255 || str_contains($value, "\0") || preg_match('//u', $value) !== 1) {
            throw new InvalidArgumentException('Invalid Hello identity text.');
        }
    }

    private static function signingKey(#[SensitiveParameter] string $encodedSeed): string
    {
        $seed = base64_decode($encodedSeed, true);
        if ($seed === false || strlen($seed) !== SODIUM_CRYPTO_SIGN_SEEDBYTES || base64_encode($seed) !== $encodedSeed) {
            throw new InvalidArgumentException('Expected a standard Base64-encoded 32-byte Ed25519 seed.');
        }

        return sodium_crypto_sign_secretkey(sodium_crypto_sign_seed_keypair($seed));
    }

    private static function sign(array $claims, #[SensitiveParameter] string $signingKey): string
    {
        $input = self::base64url('{"alg":"EdDSA","typ":"JWT"}')
            . '.' . self::base64url(json_encode($claims, JSON_THROW_ON_ERROR));

        return $input . '.' . self::base64url(sodium_crypto_sign_detached($input, $signingKey));
    }

    private static function base64url(string $value): string
    {
        return rtrim(strtr(base64_encode($value), '+/', '-_'), '=');
    }
}
