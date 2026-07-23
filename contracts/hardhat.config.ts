import { HardhatUserConfig } from "hardhat/config";
import "@nomicfoundation/hardhat-toolbox";
import "solidity-coverage";
import * as dotenv from "dotenv";

dotenv.config();

// 所有密钥/RPC 一律走环境变量,不硬编码。.env 不提交仓库,参考 .env.example。
const BSC_MAINNET_RPC_URL = process.env.BSC_MAINNET_RPC_URL || "https://bsc-dataseed1.binance.org";
const BSC_TESTNET_RPC_URL = process.env.BSC_TESTNET_RPC_URL || "https://data-seed-prebsc-1-s1.binance.org:8545";
// 部署/管理操作用的私钥(owner),仅在需要实际部署/管理时通过 --network 显式指定,本地单测不需要。
const DEPLOYER_PRIVATE_KEY = process.env.DEPLOYER_PRIVATE_KEY;
const BSCSCAN_API_KEY = process.env.BSCSCAN_API_KEY || "";
// 主网 fork 测试锁定的区块号(留空 = 用最新区块,建议锁定以保证测试可复现)。
const FORK_BLOCK_NUMBER = process.env.FORK_BLOCK_NUMBER ? Number(process.env.FORK_BLOCK_NUMBER) : undefined;

const config: HardhatUserConfig = {
  solidity: {
    version: "0.8.28",
    settings: {
      optimizer: { enabled: true, runs: 200 },
    },
  },
  networks: {
    hardhat: {
      // 阶段1 核心验证手段:fork BSC 主网,直接对真实 ATM/DTS 字节码 + 真实 DTS/ATM 池跑测试。
      // 不设置 BSC_MAINNET_RPC_URL 时退化为普通本地网络(不 fork),避免没配置环境变量时直接报错卡住。
      forking: process.env.BSC_MAINNET_RPC_URL
        ? { url: BSC_MAINNET_RPC_URL, blockNumber: FORK_BLOCK_NUMBER }
        : undefined,
      // BSC(chainId 56)不在 Hardhat 内置的"已知链硬分叉历史"名单里(那份名单只覆盖以太坊主网/
      // 测试网),fork 非以太坊链时必须显式声明,否则报错
      // "No known hardfork for execution on historical block ... The node was not configured
      // with a hardfork activation history."。这里指定从创世区块起就按 cancun(最新EVM版本)
      // 执行,足够覆盖我们关心的近期区块,不需要精确还原 BSC 历史上每次升级的确切分叉点。
      chains: {
        56: {
          hardforkHistory: {
            cancun: 0,
          },
        },
      },
    },
    bscTestnet: {
      url: BSC_TESTNET_RPC_URL,
      chainId: 97,
      accounts: DEPLOYER_PRIVATE_KEY ? [DEPLOYER_PRIVATE_KEY] : [],
    },
    bscMainnet: {
      url: BSC_MAINNET_RPC_URL,
      chainId: 56,
      accounts: DEPLOYER_PRIVATE_KEY ? [DEPLOYER_PRIVATE_KEY] : [],
    },
  },
  etherscan: {
    apiKey: {
      bsc: BSCSCAN_API_KEY,
      bscTestnet: BSCSCAN_API_KEY,
    },
  },
  gasReporter: {
    enabled: process.env.REPORT_GAS === "true",
    currency: "USD",
  },
};

export default config;
