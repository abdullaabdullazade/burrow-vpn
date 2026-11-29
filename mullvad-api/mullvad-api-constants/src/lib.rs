use std::net::{IpAddr, Ipv4Addr};

pub mod env {
    pub const API_HOST_VAR: &str = "MULLVAD_API_HOST";
    pub const API_ADDR_VAR: &str = "MULLVAD_API_ADDR";
    pub const API_FORCE_DIRECT_VAR: &str = "MULLVAD_API_FORCE_DIRECT";
    pub const DISABLE_TLS_VAR: &str = "MULLVAD_API_DISABLE_TLS";
    pub const SIGSUM_TRUSTED_PUBKEYS_VAR: &str = "MULLVAD_SIGSUM_TRUSTED_PUBKEYS";
}

/// Your API host, set at build time: `BURROW_API_HOST=vpn.example.com`.
/// It needs a Let's Encrypt certificate (the client pins ISRG Root X1).
pub const API_HOST_DEFAULT: &str = match option_env!("BURROW_API_HOST") {
    Some(host) => host,
    None => "vpn.example.com",
};
pub const PARTNER_API_HOST_DEFAULT: &str = "partner.mullvad.net";
/// Your server's IPv4 address, set at build time: `BURROW_API_IP=203.0.113.10`.
/// Used to reach the API before DNS is available.
pub const API_IP_DEFAULT: IpAddr = IpAddr::V4(match option_env!("BURROW_API_IP") {
    Some(ip) => parse_ipv4(ip),
    None => Ipv4Addr::new(203, 0, 113, 10),
});

/// Parse a dotted-quad IPv4 address at compile time.
const fn parse_ipv4(s: &str) -> Ipv4Addr {
    let b = s.as_bytes();
    let mut octets = [0u8; 4];
    let (mut i, mut part, mut value, mut digits) = (0, 0, 0u32, 0);
    while i <= b.len() {
        if i == b.len() || b[i] == b'.' {
            assert!(
                digits > 0 && value <= 255 && part < 4,
                "BURROW_API_IP is not a valid IPv4 address"
            );
            octets[part] = value as u8;
            part += 1;
            value = 0;
            digits = 0;
        } else {
            assert!(
                b[i].is_ascii_digit(),
                "BURROW_API_IP is not a valid IPv4 address"
            );
            value = value * 10 + (b[i] - b'0') as u32;
            digits += 1;
        }
        i += 1;
    }
    assert!(part == 4, "BURROW_API_IP is not a valid IPv4 address");
    Ipv4Addr::new(octets[0], octets[1], octets[2], octets[3])
}
pub const API_PORT_DEFAULT: u16 = 443;
pub const SIGSUM_TRUSTED_PUBKEYS_DEFAULT: &str = include_str!("trusted-sigsum-signing-pubkeys");

pub const API_HOST_STAGING: &str = "api.stagemole.eu";
pub const PARTNER_API_HOST_STAGING: &str = "partner.stagemole.eu";
pub const API_IP_STAGING: IpAddr = IpAddr::V4(Ipv4Addr::new(185, 217, 116, 129));
pub const API_PORT_STAGING: u16 = 443;

// FIXME: HACK: management interface uses `StatusCode` to identify throttling sometimes.
pub use http::StatusCode;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_ipv4_at_compile_time() {
        const IP: Ipv4Addr = parse_ipv4("203.0.113.10");
        assert_eq!(IP, Ipv4Addr::new(203, 0, 113, 10));
        assert_eq!(parse_ipv4("0.0.0.0"), Ipv4Addr::UNSPECIFIED);
        assert_eq!(parse_ipv4("255.255.255.255"), Ipv4Addr::BROADCAST);
    }

    #[test]
    #[should_panic]
    fn rejects_octet_over_255() {
        parse_ipv4("1.2.3.256");
    }

    #[test]
    #[should_panic]
    fn rejects_too_few_octets() {
        parse_ipv4("1.2.3");
    }

    #[test]
    #[should_panic]
    fn rejects_empty_octet() {
        parse_ipv4("1..2.3");
    }
}
