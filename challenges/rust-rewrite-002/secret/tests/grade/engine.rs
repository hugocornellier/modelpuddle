// Expected values come from the SimulationCraft C++ code (GPL-3.0), see
// secret/oracle. This file is GPL-3.0 too.

use simc_rng::{BasicRng, Engine, Rng, Xorshift128, Xorshift1024, Xoshiro256Plus};

// Values printed by the C++ code.
const XORSHIFT128: [u64; 30] = [
    0xff5e664aa2264ab1, 0x5cb3706844353952, 0x76f611e25a5011e3, 0xcfeccb7f0a0c7948,
    0x47abadddd9de9345, 0x37423c50678cdd15, 0x9890a08cc61d98a5, 0x91a182125b3dfdc4,
    0xd3e5dbe3cb93dd47, 0x5b51b331603c7565, 0xba51c0b779b65118, 0xfab00f8ee5f59835,
    0xd7edfc2e109d7af8, 0x66d0bd5689dc7f38, 0xc5eb24ce0d8c1af4, 0xc3cb5674dd19a882,
    0x20d72e43f7b97b91, 0xa39dcddf443914c5, 0xa1e7e5122f0da286, 0xe2bd2b59afb77610,
    0xba3dd09013ee6c2b, 0xa6a82b48e843a514, 0x3450b7c1089f2c03, 0x7215070f8256fcad,
    0xa06b0c7eb293b576, 0x23848e3bb15b1d17, 0x3dd2f88534777c69, 0x80e6e4503beca65c,
    0xfec61de6483ac1a3, 0x65bd9f9490b35021,
];
const XOSHIRO256PLUS: [u64; 30] = [
    0xdaac60e1ed6a4f9b, 0x3156a1da0dc08435, 0xf9ba3e3285d046ab, 0x4fd194611dba7b01,
    0x40b78599c31791bf, 0x03b1dd310503d6f4, 0x02cbb47d774525cc, 0xe2cdc0c24434ab26,
    0x288fe817477f7807, 0xb8c933a442343bd9, 0x58f85e6cef78c798, 0x25c5488fbddc57cd,
    0xf3ff0e3d5cf7f8bd, 0xe4609d29e16b001b, 0x74ead05325d16fd5, 0x93f3181bd089e546,
    0x8b7bac0c81230c13, 0x69d8c75fdc610d7c, 0xa14ce725968d4ad4, 0x4e3cb3c1679199ea,
    0xd11c4375ce185c93, 0x6f6861e693a5fc1f, 0x74c92c6f744f9981, 0xea5ac815da6b8622,
    0x51f724e3e70eaef2, 0x405eab0c549b8e46, 0xbed2b65d70f3e8a0, 0xaacb8300e7c8bb5e,
    0x49df66cb1494dfe4, 0x246478a898994000,
];
const XORSHIFT1024: [u64; 54] = [
    0x281f841bf3783c3a, 0xf1c8574b59b60d52, 0x4b4d0e3c0b4dc0f3, 0xe43d5007ba7b9d3b,
    0x592eada0beafd2fb, 0x5bff462c0dc8437a, 0x9354928ba2d74b42, 0x1404ef20e7524e77,
    0xb7e0c91ecbadb67d, 0x6d51588a7ddc0378, 0x1e163a69023fd1fa, 0xce79b9e83ac90fd9,
    0x1b02ec67a9daa51f, 0x929ff275cdcc6134, 0x8350b3102a726465, 0x82a31a21c4157aba,
    0x17c03aef9eeded5e, 0xcfa6f470debc3677, 0xe38934c8e30ce11d, 0xd2354a43b0381a90,
    0xa27d38b29846dc49, 0xd8edb9e7c83ddcc8, 0xc113ef12f13d9ea1, 0xd72c208479e059c5,
    0x8eb560b4f9adb622, 0x9861741cba3f106d, 0xa691329936923e1c, 0xfbc5979cb2141d74,
    0xf4ee34230b866772, 0xec468660590017dc, 0x1a3ea8cdb2be6807, 0xa76e8ffbe10f4956,
    0x05130e04642a7e79, 0x0460cca1a0373a02, 0x6166ea1b3ad97eab, 0xd3879c7e74b812c4,
    0x3b8eef498ac6cbe9, 0x51b99b3c2a651dab, 0xfcdec46a7272f87c, 0x304bbae5b7994698,
    0x4b5c31502303dc2b, 0xf3409db4c1457003, 0xc120b985977aa7f7, 0xcb754ff552ef6930,
    0x2af6f307f9306bd8, 0x726c1e315543160c, 0xddd7c30a5fd4d83f, 0xf23d205155b553ea,
    0x1dd585a6d76f7ca5, 0xffeb521d3614d4eb, 0x494005a89d42b067, 0xb3fe357641fbc4db,
    0xf4c8c12caa3f39b1, 0x27c5fe2a5d9aab91,
];
const XORSHIFT1024_SEEDED_AGAIN: [u64; 18] = [
    0xb2e60e18ace5db5e, 0x0f5e6a418bb723fd, 0xdc859e58f165796f, 0x19d70aada2492383,
    0x10edb10336fb1f66, 0x631cb00b1083eba5, 0x708908df8520b1b5, 0xfb191beb70b87558,
    0x72c9fe31708b3830, 0x38d00e2b2f093e6a, 0x92581a3db9995b78, 0x61a036e53a185c07,
    0x96534f7410c609e8, 0x64497db45819ce3e, 0x691f562d62bb81cf, 0x6072e34603d0cf91,
    0x8b45ba965761dadb, 0xbf1e514a0451c801,
];
// End of the C++ values.

fn check<E: Engine>(seeds: &[u64], want: &[u64]) {
    let n = want.len() / seeds.len();
    for (seed, want) in seeds.iter().zip(want.chunks(n)) {
        let mut e = E::default();
        e.seed(*seed);
        let got: Vec<u64> = (0..n).map(|_| e.next()).collect();
        assert_eq!(got, want, "seed {seed}");
    }
}

const SEEDS: [u64; 5] = [0, 1, 20261231, 0x8000000000000000, u64::MAX];

#[test]
fn xorshift128_stream() {
    check::<Xorshift128>(&SEEDS, &XORSHIFT128);
}

#[test]
fn xoshiro256plus_stream() {
    check::<Xoshiro256Plus>(&SEEDS, &XOSHIRO256PLUS);
}

#[test]
fn xorshift1024_stream() {
    check::<Xorshift1024>(&[0, 1, u64::MAX], &XORSHIFT1024);
}

#[test]
fn xorshift1024_seeded_again() {
    let mut e = Xorshift1024::default();
    e.seed(7);
    for _ in 0..5 {
        e.next();
    }
    e.seed(7);
    let got: Vec<u64> = (0..18).map(|_| e.next()).collect();
    assert_eq!(got, XORSHIFT1024_SEEDED_AGAIN);
}

#[test]
fn names() {
    assert_eq!(Xorshift128::default().name(), "xorshift128");
    assert_eq!(Rng::new().name(), "xoshiro256+");
    assert_eq!(BasicRng::<Xorshift1024>::new().name(), "xorshift1024");
}
