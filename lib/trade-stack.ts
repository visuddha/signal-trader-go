import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as apigw from 'aws-cdk-lib/aws-apigateway';
import * as dynamodb from 'aws-cdk-lib/aws-dynamodb';
import * as path from 'path';

export class TradeStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props?: cdk.StackProps) {
    super(scope, id, props);

    // DynamoDB table for trades
    const table = new dynamodb.Table(this, 'TradeTable', {
      partitionKey: { name: 'TradeID', type: dynamodb.AttributeType.STRING },
      billingMode: dynamodb.BillingMode.PAY_PER_REQUEST,
      removalPolicy: cdk.RemovalPolicy.RETAIN,
    });

    // Lambda function using the standard custom runtime (PROVIDED_AL2).
    // Build the static linux `bootstrap` into `lambda-asset/` before deploying.
    const assetPath = path.join(__dirname, '..', 'lambda-asset');
    const fn = new lambda.Function(this, 'TradeFunction', {
      runtime: lambda.Runtime.PROVIDED_AL2,
      handler: 'bootstrap', // ignored for PROVIDED_AL2 but harmless
      code: lambda.Code.fromAsset(assetPath),
      timeout: cdk.Duration.seconds(15),
      environment: {
        DDB_TABLE: table.tableName,
      },
    });

    // Grant lambda permissions to write to the table
    table.grantReadWriteData(fn);

    // API Gateway REST API with /webhook POST
    const api = new apigw.LambdaRestApi(this, 'WebhookApi', {
      handler: fn,
      proxy: false,
      defaultCorsPreflightOptions: {
        allowOrigins: apigw.Cors.ALL_ORIGINS,
        allowMethods: apigw.Cors.ALL_METHODS,
      },
    });
    const webhook = api.root.addResource('webhook');
    webhook.addMethod('POST');

    new cdk.CfnOutput(this, 'WebhookUrl', { value: api.urlForPath('/webhook') });
  }
}
