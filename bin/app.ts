#!/usr/bin/env node
import 'source-map-support/register';
import * as cdk from 'aws-cdk-lib';
import { TradeStack } from '../lib/trade-stack';

const app = new cdk.App();
new TradeStack(app, 'TradeStack');
