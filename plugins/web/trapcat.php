<?php

/**
 * Trapcat for websites in PHP. Asks Trapcat about a user when they log in or
 * register, and tells it about bans. One file, nothing else is needed.
 * PHP 7.4 or newer. See README.md.
 */
final class Trapcat
{
    private string $address;
    private string $token;
    private string $service;
    private float $timeout;

    /**
     * @param string $token   api: token: from the Trapcat config. Keep it out of files that visitors can open
     * @param string $service a name from protect: in the Trapcat config. Not needed if there is only one
     */
    public function __construct(string $token, string $address = '127.0.0.1:8787', string $service = '', float $timeout = 1.0)
    {
        $this->address = strpos($address, '://') === false ? 'http://' . $address : rtrim($address, '/');
        $this->token = $token;
        $this->service = $service;
        $this->timeout = $timeout;
    }

    /**
     * Asks about a user. Call it after the password was right, so that nobody
     * can use the account of somebody else.
     *
     * @param string|int $account the number of the account in your database, or '' if there is none yet
     * @return array{allowed: bool, action: string, code: string, wait: int} action is allow, flag, block,
     *         or unknown if Trapcat did not answer: the user is then allowed. code is for an appeal.
     *         wait is how many seconds a cooldown lasts
     */
    public function check(string $ip, string $name = '', $account = ''): array
    {
        [$status, $text] = $this->post('/v1/simple/connection', ['ip' => $ip, 'name' => $name, 'client_id' => (string) $account, 'service' => $this->service]);
        $result = ['allowed' => true, 'action' => 'unknown', 'code' => '', 'wait' => 0];
        if ($status !== 200 || !preg_match('/^(allow|flag|block) \d+(?: (wait )?(\S+))?/', $text, $m)) {
            return $result;
        }
        $result['action'] = $m[1];
        $result['allowed'] = $m[1] !== 'block';
        if (($m[2] ?? '') !== '') {
            $result['wait'] = (int) $m[3];
        } else {
            $result['code'] = $m[3] ?? '';
        }
        return $result;
    }

    /**
     * Bans a user. Returns false if Trapcat did not take it, so try again later.
     *
     * @param string|int $account as in check()
     * @param float      $days    0 is forever
     */
    public function ban(string $ip, string $name = '', $account = '', string $reason = '', float $days = 0, string $admin = ''): bool
    {
        [$status] = $this->post('/v1/simple/ban', [
            'ip' => $ip, 'name' => $name, 'client_id' => (string) $account, 'reason' => $reason,
            'duration_seconds' => (string) (int) ceil($days * 86400), 'banned_by' => $admin,
        ]);
        return $status === 201;
    }

    /**
     * Returns the IP of the visitor. Behind a proxy, name its addresses, such
     * as ['127.0.0.1', '10.0.0.0/8']. Only those are believed: anybody can
     * send the header X-Forwarded-For.
     */
    public static function visitorIp(array $proxies = []): string
    {
        $ip = $_SERVER['REMOTE_ADDR'] ?? '';
        $chain = explode(',', $_SERVER['HTTP_X_FORWARDED_FOR'] ?? '');
        while ($chain && self::inAny($ip, $proxies)) {
            $before = trim((string) array_pop($chain));
            if (!filter_var($before, FILTER_VALIDATE_IP)) {
                break;
            }
            $ip = $before;
        }
        return $ip;
    }

    private static function inAny(string $ip, array $ranges): bool
    {
        $a = @inet_pton($ip);
        foreach ($ranges as $range) {
            [$net, $bits] = explode('/', $range, 2) + [1 => null];
            $n = @inet_pton($net);
            if ($a === false || $n === false || strlen($a) !== strlen($n)) {
                continue;
            }
            $bits = $bits === null ? strlen($n) * 8 : (int) $bits;
            $mask = str_pad(str_repeat("\xff", intdiv($bits, 8)) . ($bits % 8 ? chr(0xff << (8 - $bits % 8) & 0xff) : ''), strlen($n), "\0");
            if (($a & $mask) === ($n & $mask)) {
                return true;
            }
        }
        return false;
    }

    /** @return array{0: int, 1: string} the status, or 0 without an answer, and the text */
    private function post(string $path, array $fields): array
    {
        $context = stream_context_create(['http' => [
            'method' => 'POST',
            'header' => "Content-Type: application/x-www-form-urlencoded\r\nConnection: close\r\n",
            'content' => http_build_query(['token' => $this->token] + array_filter($fields, 'strlen'), '', '&'),
            'timeout' => $this->timeout,
            'ignore_errors' => true,
            'follow_location' => 0,
        ]]);
        $text = @file_get_contents($this->address . $path, false, $context);
        $head = function_exists('http_get_last_response_headers') ? http_get_last_response_headers() : ($http_response_header ?? []); // PHP 8.4
        $status = $text !== false && preg_match('/^HTTP\S+ (\d+)/', $head[0] ?? '', $m) ? (int) $m[1] : 0;
        if ($status < 200 || $status > 299) {
            error_log('Trapcat: ' . ($status === 0 ? 'no answer from ' . $this->address : $status . ' ' . trim((string) $text)));
        }
        return [$status, trim((string) $text)];
    }
}
